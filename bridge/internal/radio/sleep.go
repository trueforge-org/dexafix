package radio

import (
	"context"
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
}

// The only operation available to the inspector is a length read. Never
// expose characteristic contents (including bonding data) to the CLI.
type lengthRead func(context.Context, string, string) (int, error)

func inspectSleep(ctx context.Context, layout LayoutReport, read lengthRead) (SleepReport, error) {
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
		n, err := read(child, pair.Service, f.UUID)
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
		}
	}
	return r, nil
}
