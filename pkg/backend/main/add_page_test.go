package mainbackend

import (
	"net/http"
	"strings"
	"testing"
)

func TestTheAddDataPageShowsWhenItsExtrasCannotBeHad(t *testing.T) {
	ts, c, st := newAuthServer(t)
	signup(t, ts, c, "kim")
	for _, table := range []string{"dexa_scans", "scale_readings", "shared_devices"} {
		breakTable(t, st, table)
	}
	code, page := body(t, c, ts.URL+"/u/1/add")
	if code != http.StatusOK || strings.Count(page, "Last: not available right now") != 2 || !strings.Contains(page, `id="scripts"`) || strings.Contains(page, `id="sending-scales"`) {
		t.Errorf("%d %s", code, page)
	}
}
