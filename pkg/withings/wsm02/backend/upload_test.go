package matbackend

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	p "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

func TestMatConsentIsForOneWireAndTheWholeInterval(t *testing.T) {
	split := time.Unix(1700000000, 0)
	before, after := split.Add(-time.Hour), split.Add(time.Hour)
	old, next := int64(1), int64(2)
	c := consent{old: {WireID: 1, UserID: 101, ValidFrom: before, ValidUntil: split}, next: {WireID: 2, UserID: 102, ValidFrom: split}}
	for _, tc := range []struct {
		wire       *int64
		start, end time.Time
		summary    bool
		want       int64
	}{
		{&old, before, split, false, 101}, {&next, split, after, false, 102}, {&old, split, after, false, 0}, {&next, before, split, false, 0},
		{nil, before, split, false, 0}, {nil, before, split, true, 101}, {nil, before, after, true, 0}, {nil, split, after, true, 102},
		{&old, split.Add(-time.Second), after, false, 0}, {&old, split, split, false, 0},
	} {
		if got := c.target(tc.wire, tc.start, tc.end, tc.summary); got != tc.want {
			t.Errorf("%+v: got %d", tc, got)
		}
	}
}

type matUploadStore struct {
	matstore.Registry
	marked bool
}

func (m *matUploadStore) Sleepers(context.Context, int64) ([]matstore.Sleeper, error) {
	return []matstore.Sleeper{{UserID: 44, WireID: 1}}, nil
}
func (m *matUploadStore) MarkUpload(context.Context, int64, time.Time) error {
	m.marked = true
	return errors.New("offline")
}
func (m *matUploadStore) Allow(context.Context, string, int, int, time.Duration) bool { return true }

func TestMatUploadFailsClosedBeforeAcknowledgement(t *testing.T) {
	st := &matUploadStore{}
	calls := 0
	svc := Service{Registry: st, Limits: st, Active: func(context.Context, int64) (map[int64]models.HouseholdMember, error) { return nil, nil },
		PutSleep: func(_ context.Context, _ string, user int64, _ []models.SleepMinute, _ []models.SleepRecord) (bodyapi.SleepResult, error) {
			calls++
			if user != 0 {
				t.Fatal("former member got data")
			}
			if calls == 1 {
				return bodyapi.SleepResult{}, errors.New("offline")
			}
			return bodyapi.SleepResult{}, nil
		}}
	now := time.Unix(1700010000, 0)
	r := matapi.Request{Kind: p.KindSummary, Payload: `{"startdate":1700000000,"enddate":1700000600}`}
	for i := 1; i <= 2; i++ {
		if out := svc.upload(t.Context(), 12, r, now); out.Status != 503 || calls != i || st.marked != (i == 2) {
			t.Fatalf("attempt %d: status %d, calls %d, marked %v", i, out.Status, calls, st.marked)
		}
	}
	for _, bad := range []matapi.Request{{Kind: p.KindSummary, Payload: `{"startdate":1700000600,"enddate":1700000000}`}, {Kind: p.KindSummary, Payload: `{}`}, {Kind: p.KindDetail, Payload: "invalid"}, {Kind: p.KindMeasure, Payload: `[]`}, {Kind: p.KindActivityUpdate}} {
		if out := svc.upload(t.Context(), 12, bad, now); out.Status != 400 || calls != 2 {
			t.Fatalf("invalid %s: %d", bad.Kind, out.Status)
		}
	}
}
