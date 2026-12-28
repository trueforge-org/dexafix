package radio

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// SleepReport describes the selected transport. Neither properties nor value
// lengths establish a model, account association, or a successful WPPS session.
type SleepReport struct {
	Version int          `json:"version"`
	Status  string       `json:"status"`
	Layout  string       `json:"layout"`
	Service string       `json:"service,omitempty"`
	Fields  []SleepField `json:"fields,omitempty"`
}

type SleepField struct {
	Role           string   `json:"role"`
	UUID           string   `json:"uuid"`
	Properties     []string `json:"properties,omitempty"`
	Status         string   `json:"status"`
	Bytes          *int     `json:"bytes,omitempty"`
	Semaphore      *byte    `json:"semaphore,omitempty"`
	IdentifierForm string   `json:"identifierForm,omitempty"`
	ServiceFlags   *byte    `json:"serviceFlags,omitempty"`
}

// Keep only the length, a one-byte semaphore or the five-byte service
// header. Never retain the identifier tail or any bonding value.
type sleepSample struct {
	length int
	prefix []byte
}

type sleepRead func(context.Context, string, string) (sleepSample, error)

func sleepMetadata(uuid string, value []byte) sleepSample {
	m := sleepSample{length: len(value)}
	switch {
	case strings.HasPrefix(uuid, "00000007-") && len(value) == 1:
		m.prefix = slices.Clone(value)
	case strings.HasPrefix(uuid, "00000008-") && (len(value) == 9 || len(value) == 11):
		m.prefix = slices.Clone(value[:5])
	}
	return m
}

// Decode only the forms built by WSM02 6201 at 0x19b78. Neither the
// identifier form nor the semaphore is evidence of account ownership.
func (f *SleepField) decode(m sleepSample) {
	p := m.prefix
	if f.Role == "semaphore" && m.length == 1 && len(p) == 1 && p[0] <= 1 {
		f.Semaphore = &p[0]
	}
	if f.Role != "service-data" || len(p) != 5 || p[0] != 0x10 || p[1] != 0x3f || p[2] != 0x11 || p[3] > 3 {
		return
	}
	switch {
	case m.length == 9 && p[4] == 0x34 && p[3]&1 != 0:
		f.IdentifierForm = "hash"
	case m.length == 11 && p[4] == 0x26 && p[3]&1 == 0:
		f.IdentifierForm = "mac"
	default:
		return
	}
	f.ServiceFlags = &p[3]
}

func inspectSleep(ctx context.Context, layout LayoutReport, read sleepRead) (SleepReport, error) {
	r := SleepReport{Version: 1, Status: "unsupported", Layout: "unknown"}
	if layout.Truncated {
		r.Status = "incomplete"
		return r, nil
	}
	var selected *LayoutService
	var pair scale.WPPService
	for _, p := range scale.WPPServices() {
		if p.Profile != scale.SharedWPPProfile && p.Profile != "WSM02" {
			continue
		}
		for i := range layout.Services {
			s := &layout.Services[i]
			if s.UUID != p.Service {
				continue
			}
			if selected != nil {
				r.Status = "ambiguous"
				return r, nil
			}
			selected, pair = s, p
		}
	}
	if selected == nil {
		return r, nil
	}
	r.Layout = "model-63"
	r.Service = pair.Service
	r.Fields = []SleepField{{Role: "wpp", UUID: pair.Characteristic}}
	if pair.Profile == scale.SharedWPPProfile {
		r.Layout = "shared-wbs12-wsm02"
		for i, role := range []string{"wpps", "bonding", "semaphore", "service-data"} {
			r.Fields = append(r.Fields, SleepField{Role: role, UUID: fmt.Sprintf("%08x%s", 5+i, pair.Service[8:])})
		}
	}
	if selected.Incomplete {
		r.Status = "incomplete"
		r.Fields = nil
		return r, nil
	}
	// Resolve all entries first. Never choose between duplicate instances.
	for i := range r.Fields {
		f := &r.Fields[i]
		f.Status = "absent"
		for _, c := range selected.Characteristics {
			if c.UUID != f.UUID {
				continue
			}
			if f.Status != "absent" {
				r.Status = "ambiguous"
				r.Fields = nil
				return r, nil
			}
			f.Properties = c.Properties
			f.Status = "present"
		}
	}
	if r.Fields[0].Status != "present" {
		return r, nil
	}
	r.Status = "available"
	for i := range r.Fields {
		f := &r.Fields[i]
		if f.Status != "present" || f.Role == "wpp" || f.Role == "wpps" {
			continue
		}
		if !slices.Contains(f.Properties, "read") {
			f.Status = "not-readable"
			continue
		}
		if err := ctx.Err(); err != nil {
			return r, err
		}
		child, cancel := context.WithTimeout(ctx, 4*time.Second)
		sample, err := read(child, pair.Service, f.UUID)
		n := sample.length
		if err == nil {
			err = child.Err()
		}
		cancel()
		switch {
		case errors.Is(err, ErrGATTDenied):
			f.Status = "denied"
			r.Status = "partial"
			for j := i + 1; j < len(r.Fields); j++ {
				if r.Fields[j].Status == "present" {
					r.Fields[j].Status = "not-attempted"
				}
			}
			return r, nil
		case err != nil:
			return r, err
		case n < 0 || n > maxGATTValueLength:
			f.Status = "invalid"
			r.Status = "partial"
		default:
			f.Status = "read"
			f.Bytes = &n
			f.decode(sample)
		}
	}
	return r, nil
}
