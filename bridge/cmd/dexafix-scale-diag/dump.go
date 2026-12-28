package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

const (
	dumpDebugMaskCommand     = uint16(0x0117)
	dumpDebugMaskTLV         = uint16(0x011e)
	dumpCommand              = uint16(0x0118)
	dumpReadModeTLV          = uint16(0x0962)
	dumpSectionTLV           = uint16(0x011f)
	dumpChunkTLV             = uint16(0x011d)
	dumpEndTLV               = uint16(0x0100)
	dumpErrorCommand         = uint16(0x0100)
	dumpErrorTLV             = uint16(0x0110)
	dumpProbeCommand         = uint16(0x0101)
	probeChallengeCommand    = uint16(0x0128)
	dumpProbeRequestTLV      = uint16(0x012a)
	dumpProbeIdentityTLV     = uint16(0x0101)
	dumpProbeFactoryStateTLV = uint16(0x012c)
	dumpExpectedName         = "Body Smart"
	dumpExpectedBootloader   = int64(2)
	dumpExpectedFirmware     = int64(1311)
	dumpExpectedFactoryState = 1
	dumpChunkMax             = 64
	dumpMaxSections          = 32
	dumpMaxBytes             = 1 << 20
	dumpProbeTimeout         = 5 * time.Second
	dumpDeadline             = 20 * time.Second
	dumpResetTimeout         = 5 * time.Second
)

type dumpOptions struct {
	ResetMask bool
}

// dumpTransport is deliberately small: frame exchange and reply handoff.
type dumpTransport interface {
	RoundTrip(context.Context, []byte) ([][]byte, error)
}

// dumpProbeInfo holds only allowlisted identity fields. MAC, secret, rescue
// version and raw bytes are parsed past and never stored or printed.
type dumpProbeInfo struct {
	Name         string `json:"name,omitempty"`
	Hardware     int64  `json:"hardware"`
	Bootloader   int64  `json:"bootloader"`
	Firmware     int64  `json:"firmware"`
	FactoryState *int   `json:"factoryState,omitempty"`
	// identity is the raw 0x0101 TLV value, kept for an explicit full probe.
	identity []byte `json:"-"`
}

func (p dumpProbeInfo) ObservedSummary() string {
	factory := "absent"
	if p.FactoryState != nil {
		factory = strconv.Itoa(*p.FactoryState)
	}
	return fmt.Sprintf("name=%s bootloader=%d firmware=%d factory-state=%s",
		probeNameDisplay(p.Name), p.Bootloader, p.Firmware, factory)
}

type dumpConfirmation struct {
	Probe   *dumpProbeInfo
	Details []string
	Profile string
}

type dumpConfirmFunc func(dumpConfirmation) bool

type dumpReport struct {
	Accepted             bool           `json:"accepted"`
	Status               string         `json:"status"`
	Profile              string         `json:"profile,omitempty"`
	Skipped              bool           `json:"skipped"`
	Sections             int            `json:"sections"`
	SectionBytes         int            `json:"sectionBytes"`
	Chunks               int            `json:"chunks"`
	Records              int            `json:"records"`
	BankMarkers          int            `json:"bankMarkers"`
	DebugState           string         `json:"debugState"`
	DebugStateHint       string         `json:"debugStateHint"`
	MaskRequest          bool           `json:"maskRequest"`
	MaskResponse         bool           `json:"maskResponse"`
	MaskResetRequested   bool           `json:"maskResetRequested"`
	MaskReset            bool           `json:"maskReset"`
	ResetProblem         string         `json:"resetProblem,omitempty"`
	SectionChunks        []int          `json:"sectionChunks,omitempty"`
	SectionIncomplete    bool           `json:"sectionIncomplete"`
	Probe                *dumpProbeInfo `json:"probe,omitempty"`
	PrerequisiteProblems []string       `json:"prerequisiteProblems,omitempty"`
	Problems             []string       `json:"problems,omitempty"`
	// rawSections is held in memory only until an explicit raw capture is
	// written or discarded; it is never serialized or printed.
	rawSections [][]byte
}

func (r dumpReport) Summary() string {
	status := r.Status
	if r.Accepted {
		status = "accepted"
	}
	profile := ""
	if r.Profile != "" {
		profile = "profile=" + r.Profile + " "
	}
	summary := fmt.Sprintf("Dump %s: %ssections=%d bytes=%d chunks=%d records=%d bankMarkers=%d debug-state=%s (memory only; raw values omitted)", status, profile, r.Sections, r.SectionBytes, r.Chunks, r.Records, r.BankMarkers, r.DebugState)
	if r.MaskResetRequested {
		switch {
		case r.MaskReset:
			summary += "; reset: zero-mask acknowledged (original debug state not verified)"
		case r.ResetProblem != "":
			summary += "; reset: zero-mask not acknowledged: " + r.ResetProblem
		default:
			summary += "; reset: zero-mask not acknowledged"
		}
	}
	if len(r.PrerequisiteProblems) > 0 {
		summary += "; prerequisites: " + strings.Join(r.PrerequisiteProblems, "; ")
	}
	if len(r.Problems) > 0 {
		summary += "; problems: " + strings.Join(r.Problems, "; ")
	}
	return summary
}

func (r *dumpReport) takeRawSections() [][]byte {
	sections := r.rawSections
	r.rawSections = nil
	return sections
}

type dumpProbeOutcome struct {
	Info     dumpProbeInfo
	HasInfo  bool
	Problems []string
}

func parseWPPFrame(raw []byte) (uint16, []byte, bool) {
	if len(raw) < 5 || raw[0] != 1 {
		return 0, nil, false
	}
	if int(binary.BigEndian.Uint16(raw[3:5])) != len(raw)-5 {
		return 0, nil, false
	}
	return binary.BigEndian.Uint16(raw[1:3]), raw[5:], true
}

func dumpErrorProblem(payload []byte) string {
	tlvs, err := (scale.Frame{Command: dumpErrorCommand, Payload: payload}).TLVs()
	if err != nil {
		return "malformed WPP error frame"
	}
	var value []byte
	count := 0
	for _, tlv := range tlvs {
		if tlv.Kind == dumpErrorTLV {
			value = tlv.Value
			count++
		}
	}
	if count != 1 || len(value) != 6 {
		return "malformed WPP error frame"
	}
	rejected := binary.BigEndian.Uint16(value[:2])
	code := int32(binary.BigEndian.Uint32(value[2:]))
	return fmt.Sprintf("scale rejected command 0x%04x (code %d)", rejected, code)
}

func probeNameDisplay(name string) string {
	const max = 64
	if len(name) > max {
		cut := max
		for cut > 0 && !utf8.RuneStart(name[cut]) {
			cut--
		}
		return strconv.Quote(name[:cut]) + "..."
	}
	return strconv.Quote(name)
}

func checkDumpPrerequisites(info dumpProbeInfo) []string {
	var problems []string
	if info.Name != dumpExpectedName {
		problems = append(problems, fmt.Sprintf("probed name %s, expected %q", probeNameDisplay(info.Name), dumpExpectedName))
	}
	if info.Bootloader != dumpExpectedBootloader {
		problems = append(problems, fmt.Sprintf("probed bootloader %d, expected %d", info.Bootloader, dumpExpectedBootloader))
	}
	if info.Firmware != dumpExpectedFirmware {
		problems = append(problems, fmt.Sprintf("probed firmware %d, expected %d", info.Firmware, dumpExpectedFirmware))
	}
	if info.FactoryState == nil {
		problems = append(problems, fmt.Sprintf("factory-state TLV 0x012c absent or invalid, expected %d", dumpExpectedFactoryState))
	} else if *info.FactoryState != dumpExpectedFactoryState {
		problems = append(problems, fmt.Sprintf("probed factory-state %d, expected %d", *info.FactoryState, dumpExpectedFactoryState))
	}
	return problems
}

func probeDumpPrerequisites(parent context.Context, t dumpTransport) (dumpProbeOutcome, error) {
	return requestIdentity(parent, t, false)
}

func requestIdentity(parent context.Context, t dumpTransport, sleep bool) (dumpProbeOutcome, error) {
	var outcome dumpProbeOutcome
	if err := parent.Err(); err != nil {
		return outcome, err
	}
	payload := scale.EncodeTLV(dumpProbeRequestTLV, []byte{1, 1, 0, 0, 0, 1})
	// The public 6251 setup trace shows the size of 0x012a, not its value.
	// Keep our existing six bytes and vary only the second TLV.
	if sleep {
		payload = append(payload, scale.EncodeTLV(0x0976, []byte{1})...)
	}
	frame, err := scale.Encode(dumpProbeCommand, payload)
	if err != nil {
		outcome.Problems = append(outcome.Problems, "identity probe could not be encoded")
		return outcome, nil
	}
	probeCtx, cancel := context.WithTimeout(parent, dumpProbeTimeout)
	defer cancel()
	replies, err := t.RoundTrip(probeCtx, frame)
	if parentErr := parent.Err(); parentErr != nil {
		return outcome, parentErr
	}
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			outcome.Problems = append(outcome.Problems, "identity probe timed out")
		case errors.Is(err, errDumpConnectionClosed):
			outcome.Problems = append(outcome.Problems, "connection closed during identity probe")
		default:
			outcome.Problems = append(outcome.Problems, "identity probe failed")
		}
		return outcome, nil
	}
	// Authentication is not an optional dump prerequisite. Stop before
	// parsing any challenge data or offering a manual override.
	for _, raw := range replies {
		if command, _, valid := parseWPPFrame(raw); valid && command == probeChallengeCommand {
			return outcome, errProbeChallenge
		}
	}
	return parseDumpProbeReplies(replies), nil
}

func parseDumpProbeReplies(replies [][]byte) dumpProbeOutcome {
	var outcome dumpProbeOutcome
	var payload []byte
	found := false
	for _, raw := range replies {
		command, framePayload, ok := parseWPPFrame(raw)
		if !ok {
			outcome.Problems = append(outcome.Problems, "malformed WPP frame")
			return outcome
		}
		switch command {
		case dumpErrorCommand:
			outcome.Problems = append(outcome.Problems, dumpErrorProblem(framePayload))
			return outcome
		case dumpProbeCommand:
			if found {
				outcome.Problems = append(outcome.Problems, "duplicate identity probe reply")
				return outcome
			}
			found = true
			payload = framePayload
		}
	}
	if !found {
		outcome.Problems = append(outcome.Problems, "identity probe reply missing")
		return outcome
	}
	info, problem := parseDumpProbePayload(payload)
	if problem != "" {
		outcome.Problems = append(outcome.Problems, problem)
		return outcome
	}
	outcome.Info = info
	outcome.HasInfo = true
	return outcome
}

func parseDumpProbePayload(payload []byte) (dumpProbeInfo, string) {
	tlvs, err := (scale.Frame{Command: dumpProbeCommand, Payload: payload}).TLVs()
	if err != nil {
		return dumpProbeInfo{}, "malformed identity probe reply"
	}
	var identity []byte
	identityCount := 0
	factoryCount := 0
	factoryInvalid := false
	factoryValue := 0
	for _, tlv := range tlvs {
		switch tlv.Kind {
		case dumpProbeIdentityTLV:
			identityCount++
			identity = tlv.Value
		case dumpProbeFactoryStateTLV:
			factoryCount++
			if len(tlv.Value) != 1 {
				factoryInvalid = true
			} else {
				factoryValue = int(tlv.Value[0])
			}
		}
	}
	if identityCount != 1 {
		return dumpProbeInfo{}, "malformed identity probe reply"
	}
	name, hardware, bootloader, firmware, ok := parseDumpProbeIdentity(identity)
	if !ok {
		return dumpProbeInfo{}, "malformed identity probe reply"
	}
	info := dumpProbeInfo{Name: name, Hardware: hardware, Bootloader: bootloader, Firmware: firmware, identity: identity}
	if factoryCount == 1 && !factoryInvalid {
		value := factoryValue
		info.FactoryState = &value
	}
	return info, ""
}

func parseDumpProbeIdentity(data []byte) (string, int64, int64, int64, bool) {
	offset := 4
	if len(data) < offset {
		return "", 0, 0, 0, false
	}
	readText := func() ([]byte, bool) {
		if offset >= len(data) {
			return nil, false
		}
		length := int(data[offset])
		offset++
		if length > len(data)-offset {
			return nil, false
		}
		value := data[offset : offset+length]
		offset += length
		if !utf8.Valid(value) {
			return nil, false
		}
		return value, true
	}
	readNumber := func() (int64, bool) {
		if len(data)-offset < 4 {
			return 0, false
		}
		value := int64(binary.BigEndian.Uint32(data[offset:]))
		offset += 4
		return value, true
	}
	nameBytes, ok := readText()
	if !ok {
		return "", 0, 0, 0, false
	}
	if _, ok = readText(); !ok { // MAC, parsed and discarded
		return "", 0, 0, 0, false
	}
	if _, ok = readText(); !ok { // secret, parsed and discarded
		return "", 0, 0, 0, false
	}
	hardware, ok := readNumber()
	if !ok {
		return "", 0, 0, 0, false
	}
	if _, ok = readText(); !ok { // identifier
		return "", 0, 0, 0, false
	}
	bootloader, ok := readNumber()
	if !ok {
		return "", 0, 0, 0, false
	}
	firmware, ok := readNumber()
	if !ok {
		return "", 0, 0, 0, false
	}
	if _, ok = readNumber(); !ok { // rescue version
		return "", 0, 0, 0, false
	}
	if offset != len(data) {
		return "", 0, 0, 0, false
	}
	return string(nameBytes), hardware, bootloader, firmware, true
}

func runDump(parent context.Context, t dumpTransport, confirm dumpConfirmFunc) (dumpReport, error) {
	return runDumpWithOptions(parent, t, confirm, dumpOptions{})
}

func runDumpWithOptions(parent context.Context, t dumpTransport, confirm dumpConfirmFunc, opts dumpOptions) (r dumpReport, retErr error) {
	r = dumpReport{Status: "rejected", DebugState: "unchanged", DebugStateHint: "mask request not sent; DBLIB 0x5B unchanged"}
	if t == nil {
		return r, errors.New("dump transport unavailable")
	}
	outcome, err := probeDumpPrerequisites(parent, t)
	if err != nil {
		return r, err
	}
	if outcome.HasInfo {
		info := outcome.Info
		r.Probe = &info
	}
	if outcome.HasInfo && scale.SleepCandidate(outcome.Info.Name, nil) {
		// Not a question of confirming: the dump commands are those of scales.
		r.PrerequisiteProblems = []string{"this is a Sleep mat, which has no dump profile"}
		r.Status, r.Skipped = "not-started", true
		return r, nil
	}
	details := append([]string(nil), outcome.Problems...)
	profileKey := ""
	if outcome.HasInfo {
		profile, matched, problems := checkDumpProfile(outcome.Info)
		if matched {
			profileKey = profile.Key
			r.Profile = profile.Key
		}
		details = append(details, problems...)
	}
	if len(details) > 0 {
		r.PrerequisiteProblems = append(r.PrerequisiteProblems, details...)
		confirmed := false
		if confirm != nil {
			confirmed = confirm(dumpConfirmation{Probe: r.Probe, Details: append([]string(nil), details...), Profile: profileKey})
		}
		if err := parent.Err(); err != nil {
			return r, err
		}
		if !confirmed {
			r.Status = "not-started"
			r.Skipped = true
			return r, nil
		}
	}
	ctx, cancel := context.WithTimeout(parent, dumpDeadline)
	defer cancel()
	maskFrame, err := scale.Encode(dumpDebugMaskCommand, scale.EncodeTLV(dumpDebugMaskTLV, []byte{0, 0, 0, 1}))
	if err != nil {
		return r, err
	}
	r.MaskRequest = true
	r.DebugState = "mask-request-sent"
	r.DebugStateHint = "DBLIB 0x5B may remain at 1; no rollback sent"
	if opts.ResetMask {
		defer func() { applyMaskReset(&r, ctx, t) }()
	}
	replies, err := t.RoundTrip(ctx, maskFrame)
	if err != nil {
		return r, err
	}
	for _, raw := range replies {
		command, payload, ok := parseWPPFrame(raw)
		if !ok {
			r.Problems = append(r.Problems, "malformed WPP frame")
			return r, nil
		}
		if command == dumpErrorCommand {
			r.Problems = append(r.Problems, dumpErrorProblem(payload))
			return r, nil
		}
		if command == dumpDebugMaskCommand {
			r.MaskResponse = true
		}
	}
	if !r.MaskResponse {
		r.Problems = append(r.Problems, "missing mask acknowledgement")
		return r, nil
	}
	dumpFrame, err := scale.Encode(dumpCommand, scale.EncodeTLV(dumpReadModeTLV, []byte{0, 0, 0, 0}))
	if err != nil {
		return r, err
	}
	expectedCurrent, gotCurrent := 0, 0
	var current []byte
	var sectionsData [][]byte
	currentOpen := false
	finalizeSection := func() bool {
		if !currentOpen {
			return true
		}
		if gotCurrent != expectedCurrent {
			r.Problems = append(r.Problems, "section size mismatch")
			r.SectionIncomplete = true
			return false
		}
		records, markers, err := countDumpRecords(current)
		if err != nil {
			r.Problems = append(r.Problems, err.Error())
			return false
		}
		r.Records += records
		r.BankMarkers += markers
		sectionsData = append(sectionsData, current)
		currentOpen = false
		return true
	}
	for r.Sections < dumpMaxSections {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		replies, err = t.RoundTrip(ctx, dumpFrame)
		if err != nil {
			return r, err
		}
		terminated := false
		for _, raw := range replies {
			command, payload, ok := parseWPPFrame(raw)
			if !ok {
				r.Problems = append(r.Problems, "malformed WPP frame")
				return r, nil
			}
			if command == dumpErrorCommand {
				r.Problems = append(r.Problems, dumpErrorProblem(payload))
				return r, nil
			}
			if command != dumpCommand {
				continue
			}
			tlvs, err := (scale.Frame{Command: dumpCommand, Payload: payload}).TLVs()
			if err != nil {
				r.Problems = append(r.Problems, "malformed dump payload")
				return r, nil
			}
		tlvLoop:
			for _, tlv := range tlvs {
				switch tlv.Kind {
				case dumpSectionTLV:
					if !finalizeSection() {
						return r, nil
					}
					if len(tlv.Value) != 8 {
						r.Problems = append(r.Problems, "invalid section header")
						return r, nil
					}
					typ := binary.BigEndian.Uint32(tlv.Value[:4])
					size := binary.BigEndian.Uint32(tlv.Value[4:])
					if typ != 3 {
						r.Problems = append(r.Problems, "unexpected section type")
						return r, nil
					}
					if r.Sections >= dumpMaxSections {
						r.Problems = append(r.Problems, "dump section limit reached")
						return r, nil
					}
					if r.SectionBytes > dumpMaxBytes || int64(size) > int64(dumpMaxBytes-r.SectionBytes) {
						r.Problems = append(r.Problems, "invalid section size")
						return r, nil
					}
					r.Sections++
					r.SectionBytes += int(size)
					expectedCurrent = int(size)
					gotCurrent = 0
					current = nil
					currentOpen = true
					r.SectionChunks = append(r.SectionChunks, 0)
				case dumpChunkTLV:
					if len(tlv.Value) < 1 || int(tlv.Value[0]) != len(tlv.Value)-1 {
						r.Problems = append(r.Problems, "chunk length mismatch")
						return r, nil
					}
					count := int(tlv.Value[0])
					if count > dumpChunkMax {
						r.Problems = append(r.Problems, "chunk too large")
						return r, nil
					}
					if !currentOpen || gotCurrent+count > expectedCurrent {
						r.Problems = append(r.Problems, "chunk exceeds section size")
						return r, nil
					}
					gotCurrent += count
					current = append(current, tlv.Value[1:]...)
					r.Chunks++
					r.SectionChunks[len(r.SectionChunks)-1]++
				case dumpEndTLV:
					if len(tlv.Value) != 0 {
						r.Problems = append(r.Problems, "non-empty end marker")
						return r, nil
					}
					terminated = true
					break tlvLoop
				}
			}
			if terminated {
				break
			}
		}
		if terminated {
			if !finalizeSection() {
				return r, nil
			}
			if r.Sections == 0 || r.Chunks == 0 {
				r.Problems = append(r.Problems, "empty dump")
				return r, nil
			}
			r.rawSections = sectionsData
			r.Accepted, r.Status = true, "accepted"
			return r, nil
		}
	}
	r.Problems = append(r.Problems, "dump section limit reached")
	return r, nil
}

func applyMaskReset(r *dumpReport, ctx context.Context, t dumpTransport) {
	r.MaskResetRequested = true
	ack, problem := resetDumpMask(ctx, t)
	if ack {
		r.MaskReset = true
		r.ResetProblem = ""
		r.DebugState = "mask-reset"
		r.DebugStateHint = "zero-mask acknowledged; original debug state not verified"
		return
	}
	r.ResetProblem = problem
	r.DebugState = "mask-request-sent"
	r.DebugStateHint = "DBLIB 0x5B may remain at 1; zero-mask reset not acknowledged"
}

func resetDumpMask(ctx context.Context, t dumpTransport) (bool, string) {
	frame, err := scale.Encode(dumpDebugMaskCommand, scale.EncodeTLV(dumpDebugMaskTLV, []byte{0, 0, 0, 0}))
	if err != nil {
		return false, "debug mask reset could not be encoded"
	}
	resetCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dumpResetTimeout)
	defer cancel()
	replies, err := t.RoundTrip(resetCtx, frame)
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return false, "debug mask reset timed out"
		case errors.Is(err, errDumpConnectionClosed):
			return false, "connection closed during debug mask reset"
		default:
			return false, "debug mask reset failed"
		}
	}
	ack := false
	for _, raw := range replies {
		command, payload, ok := parseWPPFrame(raw)
		if !ok {
			return false, "malformed WPP frame"
		}
		if command == dumpErrorCommand {
			return false, dumpErrorProblem(payload)
		}
		if command == dumpDebugMaskCommand {
			ack = true
		}
	}
	if !ack {
		return false, "missing debug mask reset acknowledgement"
	}
	return true, ""
}

func countDumpRecords(section []byte) (records, markers int, err error) {
	for i := 0; i < len(section); {
		if i+2 > len(section) {
			return 0, 0, errors.New("truncated record header")
		}
		id := binary.LittleEndian.Uint16(section[i:])
		i += 2
		if id == 0xffff {
			if i+6 > len(section) {
				return 0, 0, errors.New("truncated bank marker")
			}
			i += 6
			markers++
			continue
		}
		if i+2 > len(section) {
			return 0, 0, errors.New("truncated record length")
		}
		length := int(binary.LittleEndian.Uint16(section[i:]))
		i += 2
		if length > len(section)-i {
			return 0, 0, errors.New("truncated record 0x" + fmt.Sprintf("%x", id))
		}
		i += length
		records++
	}
	return records, markers, nil
}
