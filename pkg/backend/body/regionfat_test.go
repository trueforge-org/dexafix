package bodybackend

import (
	"context"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
)

func TestScansGetAnEstimatedRegionFatMassOnlyWhenTheUserHasAShare(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	alice := r.sub(0)

	pctOnly := models.DexaScan{MeasuredAt: day(0), WeightKg: fl(80), AndroidFatPct: fl(40), GynoidFatPct: fl(30)}
	if err := r.client.CreateScan(ctx, alice, &pctOnly); err != nil {
		t.Fatal(err)
	}
	scans, _, err := r.client.Scans(ctx, alice, bodyapi.Page{})
	if err != nil || len(scans) != 1 {
		t.Fatalf("scans: %v, %v", scans, err)
	}
	if scans[0].AndroidFatMassKg != nil || scans[0].AndroidFatMassEstimated {
		t.Fatalf("without a share nothing may be estimated: %+v", scans[0])
	}

	// One scan with the masses gives the share: android 4 kg / 0.40 / 100 kg = 0.10, gynoid 9 / 0.30 / 100 = 0.30.
	full := models.DexaScan{MeasuredAt: day(10), WeightKg: fl(100), AndroidFatPct: fl(40), AndroidFatMassKg: fl(4), GynoidFatPct: fl(30), GynoidFatMassKg: fl(9)}
	if err := r.client.CreateScan(ctx, alice, &full); err != nil {
		t.Fatal(err)
	}
	scans, _, err = r.client.Scans(ctx, alice, bodyapi.Page{})
	if err != nil || len(scans) != 2 {
		t.Fatalf("scans: %v, %v", scans, err)
	}
	for _, s := range scans {
		if *s.WeightKg == 80 {
			if s.AndroidFatMassKg == nil || *s.AndroidFatMassKg != 3.2 || !s.AndroidFatMassEstimated {
				t.Errorf("android of the 80 kg scan: %v estimated %v, want 3.2 estimated", s.AndroidFatMassKg, s.AndroidFatMassEstimated)
			}
			if s.GynoidFatMassKg == nil || *s.GynoidFatMassKg != 7.2 || !s.GynoidFatMassEstimated {
				t.Errorf("gynoid of the 80 kg scan: %v estimated %v, want 7.2 estimated", s.GynoidFatMassKg, s.GynoidFatMassEstimated)
			}
		} else {
			if *s.AndroidFatMassKg != 4 || s.AndroidFatMassEstimated {
				t.Errorf("the stored android mass changed: %v estimated %v", *s.AndroidFatMassKg, s.AndroidFatMassEstimated)
			}
		}
	}

	// The export fills them the same way, from the scans it already has.
	e, err := r.client.Export(ctx, alice)
	if err != nil {
		t.Fatal(err)
	}
	var filled int
	for _, s := range e.DexaScans {
		if s.AndroidFatMassEstimated {
			filled++
		}
	}
	if filled != 1 {
		t.Errorf("export has %d estimated scans, want 1", filled)
	}
}
