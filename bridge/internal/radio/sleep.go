package radio

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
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
	Role       string   `json:"role"`
	UUID       string   `json:"uuid"`
	Properties []string `json:"properties,omitempty"`
	Status     string   `json:"status"`
	Bytes      *int     `json:"bytes,omitempty"`
	// Decoded structural fields, safe to show without --full.
	Semaphore      *byte  `json:"semaphore,omitempty"`
	IdentifierForm string `json:"identifierForm,omitempty"`
	ServiceFlags   *byte  `json:"serviceFlags,omitempty"`
	// Raw and Identifier are set only in full mode. Raw is the whole value as
	// hex; Identifier is the service-data hash or MAC tail, likewise as hex.
	Raw        string `json:"raw,omitempty"`
	Identifier string `json:"identifier,omitempty"`
}

// sleepSample carries the whole characteristic value. The caller decides what
// to emit; the default report never prints the raw bytes.
type sleepSample struct {
	length int
	value  []byte
}

type sleepRead func(context.Context, string, string) (sleepSample, error)

// decode fills the structural fields the 6201 firmware builds at 0x19b78,
// without exposing the identifier. See docs 07-ble-setup.md.
func (f *SleepField) decode(s sleepSample) {
	v := s.value
	if f.Role == "semaphore" && s.length == 1 && len(v) == 1 && v[0] <= 1 {
		b := v[0]
		f.Semaphore = &b
	}
	if f.Role != "service-data" || len(v) < 5 || v[0] != 0x10 || v[1] != 0x3f || v[2] != 0x11 || v[3] > 3 {
		return
	}
	switch {
	case s.length == 9 && v[4] == 0x34 && v[3]&1 != 0:
		f.IdentifierForm = "hash"
	case s.length == 11 && v[4] == 0x26 && v[3]&1 == 0:
		f.IdentifierForm = "mac"
	default:
		return
	}
	flags := v[3]
	f.ServiceFlags = &flags
}

func inspectSleep(ctx context.Context, layout LayoutReport, read sleepRead, full bool) (SleepReport, error) {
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
		// WPP and WPPS carry sessions, not metadata; never read them.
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
			if full {
				f.Raw = hex.EncodeToString(sample.value)
				if f.Role == "service-data" && len(sample.value) > 5 {
					f.Identifier = hex.EncodeToString(sample.value[5:])
				}
			}
		}
	}
	return r, nil
}
