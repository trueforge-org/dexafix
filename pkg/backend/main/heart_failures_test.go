package mainbackend

import (
	"net/http"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/workers/builtin"
)

func TestTheHeartPageAndTheEcgDeleteFailCleanly(t *testing.T) {
	ts, alice, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, alice, "alice")
	if r := post(t, alice, ts.URL+"/u/1/heart/ecg/abc/delete", nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("deleting a recording whose id is not a number: %d, want 404", r.StatusCode)
	}
	if r := post(t, alice, ts.URL+"/u/1/heart/ecg/9999/delete", nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("deleting a recording that is not there: %d, want 404", r.StatusCode)
	}
	if code, _ := body(t, alice, ts.URL+"/u/1/heart"); code != http.StatusOK {
		t.Fatalf("the heart page: %d", code)
	}
	breakTable(t, st, "series")
	if code, _ := body(t, alice, ts.URL+"/u/1/heart"); code < 500 {
		t.Errorf("the heart page without its series table: %d, want a server error", code)
	}
}

func TestTheHeartPageFailsCleanlyWhenTheChartPointsCannotBeRead(t *testing.T) {
	ts, alice, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, alice, "alice")
	breakTable(t, st, "measurements")
	if code, _ := body(t, alice, ts.URL+"/u/1/heart"); code < 500 {
		t.Errorf("the heart page without its measurements table: %d, want a server error", code)
	}
}
