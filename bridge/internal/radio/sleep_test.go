package radio

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

const sharedSleepService = "00000000-0000-5749-5448-494e47530000"

func sleepValue(uuid string, v []byte) sleepSample { return sleepSample{length: len(v), value: v} }

func sleepLayout() LayoutReport {
	return parseLayout(`S 00000000-0000-5749-5448-494e47530000
C 00000004-0000-5749-5448-494e47530000 write notify
C 00000005-0000-5749-5448-494e47530000 write notify
C 00000007-0000-5749-5448-494e47530000 read notify
C 00000006-0000-5749-5448-494e47530000 read
C 00000008-0000-5749-5448-494e47530000 read
C 00000009-0000-5749-5448-494e47530000 read
S 180a
C 2a25 read
`)
}

func TestSleepReadsOnlyTheThreeReadableMetadataFields(t *testing.T) {
	var calls []string
	layout := sleepLayout()
	// Even if a peripheral declares the WPP channels readable, never read them.
	for i := range 2 {
		layout.Services[0].Characteristics[i].Properties = []string{"read"}
	}
	r, err := inspectSleep(t.Context(), layout, func(ctx context.Context, s, c string) (sleepSample, error) {
		if _, ok := ctx.Deadline(); !ok || s != sharedSleepService {
			t.Fatal(s)
		}
		calls = append(calls, c[:8])
		return sleepSample{length: len(calls) - 1}, nil
	}, false)
	if err != nil || r.Status != "available" || r.Layout != "shared-wbs12-wsm02" || len(r.Fields) != 5 || !slices.Equal(calls, []string{"00000006", "00000007", "00000008"}) {
		t.Fatal(r, err, calls)
	}
	for i, f := range r.Fields {
		if i < 2 && f.Bytes != nil || i >= 2 && (f.Bytes == nil || *f.Bytes != i-2 || f.Status != "read") {
			t.Fatal(f)
		}
	}
}

func TestSleepInspectionWillNotGuessMissingOrAmbiguousServices(t *testing.T) {
	s := sleepLayout().Services[0]
	dup := s
	dup.Characteristics = append(slices.Clone(s.Characteristics), s.Characteristics[2])
	for _, tc := range []struct {
		layout LayoutReport
		want   string
	}{
		{LayoutReport{}, "unsupported"}, {LayoutReport{Truncated: true}, "incomplete"},
		{LayoutReport{Services: []LayoutService{s, s}}, "ambiguous"},
		{LayoutReport{Services: []LayoutService{dup}}, "ambiguous"},
		{LayoutReport{Services: []LayoutService{{UUID: sharedSleepService, Incomplete: true}}}, "incomplete"},
		{parseLayout("S " + sharedSleepService + "\nC 00000006-0000-5749-5448-494e47530000 read\n"), "unsupported"},
		{parseLayout("S " + sleepWPP + "\nC 00000024-5749-5448-003f-000000000000 write notify\n"), "available"},
	} {
		r, err := inspectSleep(t.Context(), tc.layout, func(context.Context, string, string) (sleepSample, error) {
			t.Fatal("unexpected read")
			return sleepSample{}, nil
		}, false)
		if err != nil || r.Status != tc.want {
			t.Fatal(r, err)
		}
	}
}

func TestSleepInspectionStopsAfterDeniedOrFailedRead(t *testing.T) {
	for _, fail := range []error{ErrGATTDenied, context.DeadlineExceeded, errors.New("read failed")} {
		calls := 0
		r, err := inspectSleep(t.Context(), sleepLayout(), func(context.Context, string, string) (sleepSample, error) { calls++; return sleepSample{}, fail }, false)
		if calls != 1 {
			t.Fatal(calls)
		}
		if fail == ErrGATTDenied {
			if err != nil || r.Status != "partial" || r.Fields[2].Status != "denied" || r.Fields[3].Status != "not-attempted" {
				t.Fatal(r, err)
			}
		} else if !errors.Is(err, fail) {
			t.Fatal(err)
		}
	}
	layout := sleepLayout()
	layout.Services[0].Characteristics[3].Properties = nil
	r, err := inspectSleep(t.Context(), layout, func(context.Context, string, string) (sleepSample, error) { return sleepSample{length: 513}, nil }, false)
	if err != nil || r.Status != "partial" || r.Fields[2].Status != "not-readable" || r.Fields[3].Status != "invalid" {
		t.Fatal(r, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := inspectSleep(ctx, layout, nil, false); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestSleepMetadataRecognizesOnlyComplete6201Forms(t *testing.T) {
	for _, tc := range []struct {
		header     []byte
		tail, form string
	}{
		{[]byte{0x10, 0x3f, 0x11, 1, 0x34}, "hide", "hash"},
		{[]byte{0x10, 0x3f, 0x11, 3, 0x34}, "hide", "hash"},
		{[]byte{0x10, 0x3f, 0x11, 0, 0x26}, "hidden", "mac"},
		{[]byte{0x10, 0x3f, 0x11, 2, 0x26}, "hidden", "mac"},
		{[]byte{0x10, 0x3f, 0x11, 1, 0x26}, "hidden", ""},
		{[]byte{0x10, 0x3f, 0x11, 0, 0x34}, "hide", ""},
		{[]byte{0x10, 0x3f, 0x11, 1, 0x34}, "hidden", ""},
		{[]byte{0x10, 0x3f, 0x11, 0, 0x26}, "hide", ""},
		{[]byte{0x10, 0x3f, 0x11, 5, 0x34}, "hide", ""},
		{[]byte{0x10, 0x40, 0x11, 1, 0x34}, "hide", ""},
		{[]byte{0x10, 0x3f, 0x11, 1, 0x34}, "hid", ""},
	} {
		report, err := inspectSleep(t.Context(), sleepLayout(), func(_ context.Context, _, uuid string) (sleepSample, error) {
			value := append(slices.Clone(tc.header), tc.tail...)
			if strings.HasPrefix(uuid, "00000007-") {
				value = []byte{1}
			}
			if strings.HasPrefix(uuid, "00000006-") {
				value = nil
			}
			return sleepValue(uuid, value), nil
		}, false)
		if err != nil {
			t.Fatal(err)
		}
		field := report.Fields[4]
		if field.IdentifierForm != tc.form || (tc.form == "") != (field.ServiceFlags == nil) || (field.ServiceFlags != nil && *field.ServiceFlags != tc.header[3]) {
			t.Fatal(field)
		}
		if sem := report.Fields[3].Semaphore; sem == nil || *sem != 1 {
			t.Fatal(sem)
		}
		data, err := json.Marshal(report)
		if err != nil || strings.Contains(string(data), "hid") {
			t.Fatal("unsafe report")
		}
	}
}
func TestSleepSemaphoreHasTwoKnownStates(t *testing.T) {
	for _, value := range [][]byte{nil, {0}, {1}, {2}, {1, 0}} {
		f := SleepField{Role: "semaphore"}
		f.decode(sleepValue("00000007"+sharedSleepService[8:], value))
		valid := len(value) == 1 && value[0] <= 1
		if valid != (f.Semaphore != nil) || (valid && *f.Semaphore != value[0]) {
			t.Fatal(value, f)
		}
	}
}

func TestFullModeEmitsRawBytesAndIdentifier(t *testing.T) {
	macRecord := []byte{0x10, 0x3f, 0x11, 0, 0x26, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}
	read := func(_ context.Context, _, uuid string) (sleepSample, error) {
		switch {
		case strings.HasPrefix(uuid, "00000006-"):
			return sleepValue(uuid, nil), nil
		case strings.HasPrefix(uuid, "00000007-"):
			return sleepValue(uuid, []byte{1}), nil
		default:
			return sleepValue(uuid, macRecord), nil
		}
	}
	// Default: no raw bytes, no identifier.
	redacted, err := inspectSleep(t.Context(), sleepLayout(), read, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range redacted.Fields {
		if f.Raw != "" || f.Identifier != "" {
			t.Fatalf("redacted report leaked raw data: %+v", f)
		}
	}
	// Full: raw hex of each read field, and the service-data identifier tail.
	full, err := inspectSleep(t.Context(), sleepLayout(), read, true)
	if err != nil {
		t.Fatal(err)
	}
	sd := full.Fields[4]
	if sd.Role != "service-data" || sd.Raw != "103f11002600aabbccddeeff"[:len("103f110026")]+"aabbccddeeff" || sd.Identifier != "aabbccddeeff" || sd.IdentifierForm != "mac" {
		t.Fatalf("service-data full: %+v", sd)
	}
	if sem := full.Fields[3]; sem.Raw != "01" || sem.Semaphore == nil || *sem.Semaphore != 1 {
		t.Fatalf("semaphore full: %+v", sem)
	}
	if bonding := full.Fields[2]; bonding.Raw != "" || bonding.Bytes == nil || *bonding.Bytes != 0 {
		t.Fatalf("empty bonding read: %+v", bonding)
	}
}
