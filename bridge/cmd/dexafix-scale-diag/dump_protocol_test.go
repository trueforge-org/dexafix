package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

type dumpFakeScale struct {
	writes      [][]byte
	contexts    []context.Context
	onRoundTrip func(call int, packet []byte) ([][]byte, error)
}

func (f *dumpFakeScale) RoundTrip(ctx context.Context, packet []byte) ([][]byte, error) {
	f.writes = append(f.writes, append([]byte(nil), packet...))
	f.contexts = append(f.contexts, ctx)
	if f.onRoundTrip != nil {
		return f.onRoundTrip(len(f.writes), packet)
	}
	return nil, nil
}

func appendFrame(dst []byte, command uint16, payload []byte) []byte {
	frame, err := scale.Encode(command, payload)
	if err != nil {
		panic(err)
	}
	return append(dst, frame...)
}

func dumpResponse(command uint16, payload []byte) [][]byte {
	return [][]byte{appendFrame(nil, command, payload)}
}

func intPtr(v int) *int { return &v }

func probePayload(name string, bootloader, firmware int64, factory *int) []byte {
	var value []byte
	text := func(s string) {
		value = append(value, byte(len(s)))
		value = append(value, s...)
	}
	number := func(n uint32) { value = binary.BigEndian.AppendUint32(value, n) }
	number(0)
	text(name)
	text("AA:BB:CC:DD:EE:FF")
	text("00112233445566aa")
	number(0xffffff)
	text("diag")
	number(uint32(bootloader))
	number(uint32(firmware))
	number(0xffffff)
	payload := scale.EncodeTLV(dumpProbeIdentityTLV, value)
	if factory != nil {
		payload = append(payload, scale.EncodeTLV(dumpProbeFactoryStateTLV, []byte{byte(*factory)})...)
	}
	return payload
}

func probeReply(name string, bootloader, firmware int64, factory *int) [][]byte {
	return dumpResponse(dumpProbeCommand, probePayload(name, bootloader, firmware, factory))
}

func defaultProbeReply() [][]byte {
	return probeReply("Body Smart", 2, 1311, intPtr(1))
}

func sectionHeader(size int) []byte {
	header := make([]byte, 8)
	binary.BigEndian.PutUint32(header[:4], 3)
	binary.BigEndian.PutUint32(header[4:], uint32(size))
	return scale.EncodeTLV(dumpSectionTLV, header)
}

func chunkTLV(data []byte) []byte {
	return scale.EncodeTLV(dumpChunkTLV, append([]byte{byte(len(data))}, data...))
}

func recordBytes(id uint16, payload []byte) []byte {
	out := make([]byte, 4, 4+len(payload))
	binary.LittleEndian.PutUint16(out, id)
	binary.LittleEndian.PutUint16(out[2:], uint16(len(payload)))
	return append(out, payload...)
}

func bankMarker() []byte {
	return []byte{0xff, 0xff, 0x01, 0x00, 0x02, 0x03, 0x04, 0x05}
}

func validSection() []byte {
	payload := []byte("synthetic-record-bytes")
	section := recordBytes(0x0001, payload)
	return append(section, bankMarker()...)
}

func validProbeAndMask(call int) ([][]byte, error) {
	switch call {
	case 1:
		return defaultProbeReply(), nil
	case 2:
		return dumpResponse(dumpDebugMaskCommand, scale.EncodeTLV(dumpEndTLV, nil)), nil
	}
	return nil, nil
}

func TestDumpRequestsDocumentedProbeMaskAndFullReadThenValidatesFramesInMemory(t *testing.T) {
	fake := &dumpFakeScale{}
	section := validSection()
	fake.onRoundTrip = func(call int, packet []byte) ([][]byte, error) {
		switch call {
		case 1:
			want := appendFrame(nil, dumpProbeCommand, scale.EncodeTLV(dumpProbeRequestTLV, []byte{1, 1, 0, 0, 0, 1}))
			if string(packet) != string(want) {
				t.Fatalf("probe request = %x, want %x", packet, want)
			}
			return defaultProbeReply(), nil
		case 2:
			want := appendFrame(nil, 0x0117, scale.EncodeTLV(0x011e, []byte{0, 0, 0, 1}))
			if string(packet) != string(want) {
				t.Fatalf("mask request = %x, want %x", packet, want)
			}
			return dumpResponse(0x0117, scale.EncodeTLV(0x0100, nil)), nil
		case 3:
			want := appendFrame(nil, 0x0118, scale.EncodeTLV(0x0962, []byte{0, 0, 0, 0}))
			if string(packet) != string(want) {
				t.Fatalf("dump request = %x, want %x", packet, want)
			}
			p := append(sectionHeader(len(section)), chunkTLV(section)...)
			return dumpResponse(0x0118, p), nil
		default:
			return dumpResponse(0x0118, scale.EncodeTLV(0x0100, nil)), nil
		}
	}
	report, err := runDump(context.Background(), fake, nil)
	if err != nil || !report.Accepted || report.Status != "accepted" {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if report.Sections != 1 || report.SectionBytes != len(section) || report.Chunks != 1 || report.Records != 1 || report.BankMarkers != 1 || report.DebugState != "mask-request-sent" {
		t.Fatalf("report=%+v", report)
	}
	if strings.Contains(report.Summary(), "synthetic") || len(fake.writes) != 4 {
		t.Fatalf("summary=%q writes=%d", report.Summary(), len(fake.writes))
	}
}

func TestDumpAccumulatesAllSectionsAndCountsEveryRecord(t *testing.T) {
	sectionA := append(recordBytes(0x0001, []byte("private-a")), bankMarker()...)
	sectionB := append(recordBytes(0x0002, []byte("private-b")), recordBytes(0x0003, []byte("private-c"))...)
	sectionB = append(sectionB, bankMarker()...)
	fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
		if call <= 2 {
			return validProbeAndMask(call)
		}
		if call == 3 {
			payload := append(sectionHeader(len(sectionA)), chunkTLV(sectionA)...)
			payload = append(payload, sectionHeader(len(sectionB))...)
			payload = append(payload, chunkTLV(sectionB)...)
			return dumpResponse(0x0118, payload), nil
		}
		return dumpResponse(0x0118, scale.EncodeTLV(0x0100, nil)), nil
	}}
	report, err := runDump(context.Background(), fake, nil)
	if err != nil || !report.Accepted {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if report.Sections != 2 || report.SectionBytes != len(sectionA)+len(sectionB) || report.Chunks != 2 ||
		report.Records != 3 || report.BankMarkers != 2 || len(report.SectionChunks) != 2 ||
		report.SectionChunks[0] != 1 || report.SectionChunks[1] != 1 {
		t.Fatalf("report=%+v", report)
	}
	if strings.Contains(report.Summary(), "private") {
		t.Fatalf("summary leaked raw data: %s", report.Summary())
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "private") || strings.Contains(string(encoded), "00112233445566aa") || strings.Contains(string(encoded), "AA:BB") {
		t.Fatalf("report leaked raw or private data: %s", encoded)
	}
}

func TestDumpRejectsIncompleteEarlierSectionBeforeAcceptingNextHeader(t *testing.T) {
	fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
		if call <= 2 {
			return validProbeAndMask(call)
		}
		if call == 3 {
			payload := append(sectionHeader(6), chunkTLV([]byte{1, 2, 3, 4})...)
			payload = append(payload, sectionHeader(4)...)
			return dumpResponse(0x0118, payload), nil
		}
		return dumpResponse(0x0118, scale.EncodeTLV(0x0100, nil)), nil
	}}
	report, err := runDump(context.Background(), fake, nil)
	if err != nil || report.Status != "rejected" || report.Accepted || !contains(report.Problems, "section size mismatch") || !report.SectionIncomplete {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if report.Sections != 1 {
		t.Fatalf("next header accepted after incomplete section: %+v", report)
	}
}

func TestDumpRejectsMalformedRecordInEverySection(t *testing.T) {
	bad := []byte{0x01, 0x00, 0x0a, 0x00, 0x01, 0x02} // declared record length exceeds section
	good := append(recordBytes(0x0001, []byte("ok")), bankMarker()...)
	for _, order := range []string{"bad-first", "bad-second"} {
		t.Run(order, func(t *testing.T) {
			first, second := bad, good
			if order == "bad-second" {
				first, second = good, bad
			}
			fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
				if call <= 2 {
					return validProbeAndMask(call)
				}
				if call == 3 {
					payload := append(sectionHeader(len(first)), chunkTLV(first)...)
					payload = append(payload, sectionHeader(len(second))...)
					payload = append(payload, chunkTLV(second)...)
					return dumpResponse(0x0118, payload), nil
				}
				return dumpResponse(0x0118, scale.EncodeTLV(0x0100, nil)), nil
			}}
			report, err := runDump(context.Background(), fake, nil)
			if err != nil || report.Accepted || report.Status != "rejected" {
				t.Fatalf("report=%+v err=%v", report, err)
			}
			found := false
			for _, problem := range report.Problems {
				if strings.Contains(problem, "truncated record") {
					found = true
				}
			}
			if !found {
				t.Fatalf("malformed record was not rejected: %+v", report.Problems)
			}
		})
	}
}

func TestDumpRejectsNonEmptyEndMarker(t *testing.T) {
	section := validSection()
	fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
		if call <= 2 {
			return validProbeAndMask(call)
		}
		if call == 3 {
			payload := append(sectionHeader(len(section)), chunkTLV(section)...)
			payload = append(payload, scale.EncodeTLV(dumpEndTLV, []byte{1})...)
			return dumpResponse(0x0118, payload), nil
		}
		return dumpResponse(0x0118, scale.EncodeTLV(dumpEndTLV, nil)), nil
	}}
	report, err := runDump(context.Background(), fake, nil)
	if err != nil || report.Accepted || !contains(report.Problems, "non-empty end marker") {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if !strings.Contains(report.Summary(), "non-empty end marker") {
		t.Fatalf("summary did not report problem: %s", report.Summary())
	}
}

func TestDumpReportsWPPErrorFrameWithoutRetryingToSectionLimit(t *testing.T) {
	errorPayload := append([]byte{0x01, 0x18}, []byte{0xff, 0xff, 0xff, 0xfd}...)
	fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
		if call <= 2 {
			return validProbeAndMask(call)
		}
		return dumpResponse(dumpErrorCommand, scale.EncodeTLV(dumpErrorTLV, errorPayload)), nil
	}}
	report, err := runDump(context.Background(), fake, nil)
	if err != nil || report.Accepted || report.Status != "rejected" {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if !contains(report.Problems, "scale rejected command 0x0118 (code -3)") {
		t.Fatalf("problems=%v", report.Problems)
	}
	if len(fake.writes) != 3 || contains(report.Problems, "dump section limit reached") {
		t.Fatalf("writes=%d report=%+v", len(fake.writes), report)
	}
}

func TestDumpReportsWPPErrorFrameDuringMask(t *testing.T) {
	errorPayload := append([]byte{0x01, 0x17}, []byte{0xff, 0xff, 0xff, 0xff}...)
	fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
		if call == 1 {
			return defaultProbeReply(), nil
		}
		return dumpResponse(dumpErrorCommand, scale.EncodeTLV(dumpErrorTLV, errorPayload)), nil
	}}
	report, err := runDump(context.Background(), fake, nil)
	if err != nil || report.Accepted || !contains(report.Problems, "scale rejected command 0x0117 (code -1)") || report.DebugState != "mask-request-sent" {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}

func TestDumpRejectsMalformedErrorFrameAndFrame(t *testing.T) {
	for name, reply := range map[string][][]byte{
		"malformed error payload":   dumpResponse(dumpErrorCommand, scale.EncodeTLV(dumpErrorTLV, []byte{1, 2})),
		"malformed error TLV":       dumpResponse(dumpErrorCommand, []byte{0, 1, 0, 5, 1}),
		"error without TLV":         dumpResponse(dumpErrorCommand, nil),
		"short frame":               {[]byte{1, 1}},
		"frame length mismatch":     {[]byte{1, 1, 0x18, 0, 5, 0}},
		"malformed dump payload":    dumpResponse(0x0118, []byte{0, 1, 0, 5, 1}),
		"chunk before header":       dumpResponse(0x0118, chunkTLV([]byte{1})),
		"chunk length mismatch":     dumpResponse(0x0118, scale.EncodeTLV(dumpChunkTLV, []byte{2, 1})),
		"chunk too large":           dumpResponse(0x0118, append(scale.EncodeTLV(dumpSectionTLV, []byte{0, 0, 0, 3, 0, 0, 0, 65}), scale.EncodeTLV(dumpChunkTLV, append([]byte{65}, make([]byte, 65)...))...)),
		"invalid section header":    dumpResponse(0x0118, scale.EncodeTLV(dumpSectionTLV, []byte{0, 0, 0, 3})),
		"unexpected section type":   dumpResponse(0x0118, scale.EncodeTLV(dumpSectionTLV, []byte{0, 0, 0, 4, 0, 0, 0, 1})),
		"section size beyond limit": dumpResponse(0x0118, scale.EncodeTLV(dumpSectionTLV, []byte{0, 0, 0, 3, 0, 16, 0, 1})),
	} {
		t.Run(name, func(t *testing.T) {
			fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
				if call <= 2 {
					return validProbeAndMask(call)
				}
				return reply, nil
			}}
			report, err := runDump(context.Background(), fake, nil)
			if err != nil || report.Accepted || len(report.Problems) == 0 {
				t.Fatalf("report=%+v err=%v", report, err)
			}
		})
	}
}

func TestDumpRejectsEmptyDumpAndMissingMaskAck(t *testing.T) {
	t.Run("empty dump", func(t *testing.T) {
		fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
			if call <= 2 {
				return validProbeAndMask(call)
			}
			return dumpResponse(0x0118, scale.EncodeTLV(dumpEndTLV, nil)), nil
		}}
		report, err := runDump(context.Background(), fake, nil)
		if err != nil || report.Accepted || !contains(report.Problems, "empty dump") {
			t.Fatalf("report=%+v err=%v", report, err)
		}
	})
	t.Run("missing mask ack", func(t *testing.T) {
		fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
			if call == 1 {
				return defaultProbeReply(), nil
			}
			return nil, nil
		}}
		report, err := runDump(context.Background(), fake, nil)
		if err != nil || report.Accepted || !contains(report.Problems, "missing mask acknowledgement") {
			t.Fatalf("report=%+v err=%v", report, err)
		}
	})
}

func TestDumpRejectsTruncatedChunkWithSpecificReason(t *testing.T) {
	fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
		if call <= 2 {
			return validProbeAndMask(call)
		}
		if call == 3 {
			p := append(scale.EncodeTLV(0x011f, []byte{0, 0, 0, 3, 0, 0, 0, 4}), scale.EncodeTLV(0x011d, []byte{2, 1, 2})...)
			return dumpResponse(0x0118, p), nil
		}
		return dumpResponse(0x0118, scale.EncodeTLV(0x0100, nil)), nil
	}}
	report, err := runDump(context.Background(), fake, nil)
	if err != nil || report.Status != "rejected" || report.Accepted || !contains(report.Problems, "section size mismatch") || !report.SectionIncomplete {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}

func TestDumpRejectsSectionSizeMismatchWithSpecificReason(t *testing.T) {
	fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
		if call <= 2 {
			return validProbeAndMask(call)
		}
		if call == 3 {
			p := append(scale.EncodeTLV(0x011f, []byte{0, 0, 0, 3, 0, 0, 0, 9}), scale.EncodeTLV(0x011d, []byte{2, 1, 2})...)
			return dumpResponse(0x0118, p), nil
		}
		return dumpResponse(0x0118, scale.EncodeTLV(0x0100, nil)), nil
	}}
	report, err := runDump(context.Background(), fake, nil)
	if err != nil || report.Status != "rejected" || report.Accepted || !contains(report.Problems, "section size mismatch") || !report.SectionIncomplete {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}

func TestDumpReportsSectionLimitWithoutAcceptingExtraSection(t *testing.T) {
	var payload []byte
	for i := 0; i < dumpMaxSections+1; i++ {
		payload = append(payload, sectionHeader(0)...)
	}
	fake := &dumpFakeScale{onRoundTrip: func(call int, _ []byte) ([][]byte, error) {
		if call <= 2 {
			return validProbeAndMask(call)
		}
		return dumpResponse(0x0118, payload), nil
	}}
	report, err := runDump(context.Background(), fake, nil)
	if err != nil || report.Accepted || !contains(report.Problems, "dump section limit reached") || report.Sections != dumpMaxSections {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}

func TestCountDumpRecordsRejectsMalformedInputs(t *testing.T) {
	for name, section := range map[string][]byte{
		"truncated header":  {0x01},
		"truncated marker":  {0xff, 0xff, 0x01},
		"truncated length":  {0x01, 0x00, 0x02},
		"truncated payload": {0x01, 0x00, 0x04, 0x00, 0x01},
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := countDumpRecords(section); err == nil {
				t.Fatal("malformed section accepted")
			}
		})
	}
}

func contains(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}
