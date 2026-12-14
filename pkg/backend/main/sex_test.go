package mainbackend

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

func TestTheProfileSavesShowsExportsAndClearsASex(t *testing.T) {
	ts, c, st := newAuthServer(t)
	signup(t, ts, c, "alice")
	form := func(sex string) url.Values {
		return url.Values{"username": {"alice"}, "email": {"alice@example.com"}, "sex": {sex}}
	}
	if _, b := body(t, c, ts.URL+"/u/1/export/profile"); !strings.Contains(b, `"sex": null`) {
		t.Fatalf("the export of a user without a sex:\n%s", b)
	}
	if r := post(t, c, ts.URL+"/u/1/profile", form("intersex")); r.StatusCode != 303 {
		t.Fatalf("save: %d", r.StatusCode)
	}
	if u, err := st.GetUser(context.Background(), 1); err != nil || u.Sex != "intersex" {
		t.Fatalf("stored: %q %v", u.Sex, err)
	}
	if _, b := body(t, c, ts.URL+"/u/1/settings"); !strings.Contains(b, `<option value="intersex" selected>`) {
		t.Fatalf("settings form not filled:\n%s", b)
	}
	if _, b := body(t, c, ts.URL+"/u/1/export/profile"); !strings.Contains(b, `"sex": "intersex"`) {
		t.Fatalf("the profile export lacks the sex:\n%s", b)
	}
	if r := post(t, c, ts.URL+"/u/1/profile", form("intersex")); r.StatusCode != 303 {
		t.Fatalf("same value: %d", r.StatusCode)
	}
	if r := post(t, c, ts.URL+"/u/1/profile", form("robot")); r.StatusCode != 422 {
		t.Fatalf("invalid: %d", r.StatusCode)
	}
	if u, _ := st.GetUser(context.Background(), 1); u.Sex != "intersex" {
		t.Fatalf("a refused save changed the sex: %q", u.Sex)
	}
	if r := post(t, c, ts.URL+"/u/1/profile", form("")); r.StatusCode != 303 {
		t.Fatalf("clear: %d", r.StatusCode)
	}
	if u, _ := st.GetUser(context.Background(), 1); u.Sex != "" {
		t.Fatalf("not cleared: %q", u.Sex)
	}
}

func TestAProfileSaveFailsWhenTheSexCannotBeStored(t *testing.T) {
	env := newAdminEnv(t)
	env.flaky.failOn("UpdateUserSex")
	code, _ := env.do(t, "POST", "/u/1/profile", url.Values{"username": {"root"}, "email": {"root@example.com"}, "sex": {"male"}})
	if code < 500 {
		t.Fatalf("a failed sex write answered %d", code)
	}
	if u, _ := env.st.GetUser(context.Background(), 1); u.Sex != "" {
		t.Fatalf("stored anyway: %q", u.Sex)
	}
}
