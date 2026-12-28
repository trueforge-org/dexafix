package radio

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const sleepWPP = "00000020-5749-5448-003f-000000000000"

func TestLayoutListingBecomesFullUUIDsAndKnownWords(t *testing.T) {
	got := parseLayout("C 2A00 read\nS 180A\nC 2A24 read\nS " + strings.ToUpper(sleepWPP) +
		"\nC 00000024-5749-5448-003F-000000000000 write notify PRIVATE!\nC nonsense read\nS 180F\nE\nS nonsense\nC 2A19 read\n")
	want := LayoutReport{Services: []LayoutService{
		{UUID: "0000180a-0000-1000-8000-00805f9b34fb", Characteristics: []LayoutCharacteristic{{"00002a24-0000-1000-8000-00805f9b34fb", []string{"read"}}}},
		{UUID: sleepWPP, Characteristics: []LayoutCharacteristic{{"00000024-5749-5448-003f-000000000000", []string{"write", "notify"}}}},
		{UUID: "0000180f-0000-1000-8000-00805f9b34fb", Characteristics: []LayoutCharacteristic{}, Incomplete: true},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	if empty := parseLayout(""); empty.Services == nil || len(empty.Services) != 0 {
		t.Fatalf("%+v", empty)
	}
}

func TestLayoutIsBounded(t *testing.T) {
	var services, fields strings.Builder
	fields.WriteString("S 180A\n")
	for i := range 300 {
		fmt.Fprintf(&services, "S %04X\n", i)
		fmt.Fprintf(&fields, "C %04X read\n", i)
	}
	if got := parseLayout(services.String()); len(got.Services) != maxLayoutServices || !got.Truncated {
		t.Fatal(len(got.Services), got.Truncated)
	}
	if got := parseLayout(fields.String()); len(got.Services[0].Characteristics) != maxLayoutCharacteristics || !got.Truncated {
		t.Fatal(len(got.Services[0].Characteristics), got.Truncated)
	}
}

type fakeLayout struct {
	calls                        []string
	openErr, layoutErr, closeErr error
}

func (f *fakeLayout) open(context.Context) error { f.calls = append(f.calls, "open"); return f.openErr }
func (f *fakeLayout) layout(context.Context) (string, error) {
	f.calls = append(f.calls, "layout")
	return "S 180A\n", f.layoutErr
}
func (f *fakeLayout) close(ctx context.Context) error {
	f.calls = append(f.calls, "close")
	return errors.Join(ctx.Err(), f.closeErr)
}

func TestLayoutConnectionIsAlwaysClosed(t *testing.T) {
	boom := errors.New("boom")
	for _, tc := range []struct {
		f     fakeLayout
		calls string
		fails bool
	}{
		{fakeLayout{}, "open layout close", false},
		{fakeLayout{openErr: boom}, "open close", true},
		{fakeLayout{layoutErr: boom}, "open layout close", true},
		{fakeLayout{closeErr: boom}, "open layout close", true},
	} {
		ctx, cancel := context.WithCancel(t.Context())
		cancel() // the clean-up must not depend on the inspection's context
		_, err := listLayout(ctx, &tc.f)
		if (err != nil) != tc.fails || !slices.Equal(tc.f.calls, strings.Fields(tc.calls)) {
			t.Errorf("%v %v", tc.f.calls, err)
		}
	}
}

func TestDiagnosticBackendIsSeparateFromTheBridges(t *testing.T) {
	if DiagnosticBackend() == nil || DiagnosticBackend() == Factory(nil)("WBS13") {
		t.Fatal("the diagnostics share the bridge's backend")
	}
}
