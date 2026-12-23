package mainbackend

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

func TestEstimatesAndSettingsEndpointsRefuseAndFailCleanly(t *testing.T) {
	cases := []struct {
		name, method, path, body string
		breakIt                  func(*testing.T, *jobRig)
		want                     int
	}{
		{"estimates for a number of days that is not one", "GET", "/users/2/pages/estimates?days=many", "", nil, http.StatusBadRequest},
		{"estimates for no days at all", "GET", "/users/2/pages/estimates?days=0", "", nil, http.StatusBadRequest},
		{"estimates without the body service", "GET", "/users/2/pages/estimates", "", func(t *testing.T, r *jobRig) { r.b.body = bodyService{c: bodyDown(t)} }, http.StatusServiceUnavailable},
		{"hidden columns that are not JSON", "POST", "/users/2/estimates/columns", "{nope", nil, http.StatusBadRequest},
		{"hidden columns the database refuses", "POST", "/users/2/estimates/columns", `{"hidden":["weight_kg","nonsense"]}`, func(t *testing.T, r *jobRig) { refuseWrites(t, r.st, "users", "id", "2") }, http.StatusInternalServerError},
		{"hidden columns", "POST", "/users/2/estimates/columns", `{"hidden":["weight_kg","nonsense"]}`, nil, http.StatusNoContent},
		{"chart fields that are not JSON", "POST", "/users/2/estimates/charts", "{nope", nil, http.StatusBadRequest},
		{"chart fields the database refuses", "POST", "/users/2/estimates/charts", `{"fields":["weight_kg"]}`, func(t *testing.T, r *jobRig) { refuseWrites(t, r.st, "users", "id", "2") }, http.StatusInternalServerError},
		{"chart fields", "POST", "/users/2/estimates/charts", `{"fields":["weight_kg","nonsense"]}`, nil, http.StatusNoContent},
		{"uncertainty options that are not JSON", "POST", "/users/2/estimates/uncertainty", "{nope", nil, http.StatusBadRequest},
		{"uncertainty options the database refuses", "POST", "/users/2/estimates/uncertainty", `{"chart":true}`, func(t *testing.T, r *jobRig) { refuseWrites(t, r.st, "users", "id", "2") }, http.StatusInternalServerError},
		{"uncertainty options", "POST", "/users/2/estimates/uncertainty", `{"chart":true,"tiles":false}`, nil, http.StatusNoContent},
		{"units that are not JSON", "POST", "/users/2/units", "{nope", nil, http.StatusBadRequest},
		{"a weight unit that is not one", "POST", "/users/2/units", `{"weight":"oz"}`, nil, http.StatusUnprocessableEntity},
		{"a height unit that is not one", "POST", "/users/2/units", `{"height":"m"}`, nil, http.StatusUnprocessableEntity},
		{"units the database refuses", "POST", "/users/2/units", `{"weight":"lb"}`, func(t *testing.T, r *jobRig) { refuseWrites(t, r.st, "users", "id", "2") }, http.StatusInternalServerError},
		{"units", "POST", "/users/2/units", `{"weight":"st","height":"ft"}`, nil, http.StatusNoContent},
		{"the settings page without the access tokens", "GET", "/users/2/pages/settings", "", func(t *testing.T, r *jobRig) { r.flaky.failOn("ListAccessTokens") }, http.StatusInternalServerError},
		{"the settings page without the audit log", "GET", "/users/2/pages/settings", "", func(t *testing.T, r *jobRig) { breakTable(t, r.st, "audit_log") }, http.StatusInternalServerError},
		{"settings that are not JSON", "POST", "/users/2/settings", "{nope", nil, http.StatusBadRequest},
		{"settings the database refuses", "POST", "/users/2/settings", `{"athlete_default":true}`, func(t *testing.T, r *jobRig) { refuseWrites(t, r.st, "users", "id", "2") }, http.StatusInternalServerError},
		{"the profile export without the identities table", "GET", "/users/2/export/profile", "", func(t *testing.T, r *jobRig) { breakTable(t, r.st, "user_identities") }, http.StatusInternalServerError},
		{"the data export without the body service", "GET", "/users/2/export/data", "", func(t *testing.T, r *jobRig) { r.b.body = bodyService{c: bodyDown(t)} }, http.StatusServiceUnavailable},
		{"the profile export", "GET", "/users/2/export/profile", "", nil, http.StatusOK},
		{"the data export", "GET", "/users/2/export/data", "", nil, http.StatusOK},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newJobRig(t)
			if c.breakIt != nil {
				c.breakIt(t, r)
			}
			if got := r.raw(c.method, c.path, c.body); got != c.want {
				t.Fatalf("%s %s: status %d, want %d", c.method, c.path, got, c.want)
			}
		})
	}
}

func TestChartFieldsAreKeptKnownOnceInOrderAndApartFromTheColumns(t *testing.T) {
	r := newJobRig(t)
	ctx := context.Background()
	u, err := r.st.GetUser(ctx, 2)
	if err != nil || u.ChartFields != nil {
		t.Fatalf("a user who never chose: %v, %v", u.ChartFields, err)
	}
	if err := r.api.SaveHiddenColumns(r.alice, 2, []string{"bmi"}); err != nil {
		t.Fatal(err)
	}
	if err := r.api.SaveChartFields(r.alice, 2, []string{"bmi", "bogus", "weight_kg", "bmi"}); err != nil {
		t.Fatal(err)
	}
	u, _ = r.st.GetUser(ctx, 2)
	if !reflect.DeepEqual(u.ChartFields, []string{"weight_kg", "bmi"}) || !reflect.DeepEqual(u.HiddenColumns, []string{"bmi"}) {
		t.Fatalf("charts %v, hidden columns %v", u.ChartFields, u.HiddenColumns)
	}
	if err := r.api.SaveChartFields(r.alice, 2, nil); err != nil {
		t.Fatal(err)
	}
	u, _ = r.st.GetUser(ctx, 2)
	if u.ChartFields == nil || len(u.ChartFields) != 0 {
		t.Fatalf("choosing no graph must differ from never choosing: %#v", u.ChartFields)
	}
	su := apiclient.NewSessionUser(u)
	if got := su.Model(); got.ChartFields == nil {
		t.Fatalf("the session keeps the choice: %#v", got.ChartFields)
	}
}
