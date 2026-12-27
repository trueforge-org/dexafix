package mainbackend

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestBirthDatesAreParsedAndLimited(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		raw    string
		want   string // "" means none
		wantOK bool
	}{
		{"", "", true},
		{"  ", "", true},
		{"1985-03-09", "1985-03-09", true},
		{" 1985-03-09 ", "1985-03-09", true},
		{"2021-06-15", "2021-06-15", true}, // exactly 5 years
		{"2021-06-16", "", false},          // not yet 5
		{"2026-06-16", "", false},          // the future
		{"1906-06-15", "1906-06-15", true}, // exactly 120
		{"1906-06-14", "", false},
		{"09-03-1985", "", false},
		{"nope", "", false},
	} {
		got, ok := parseBirthDate(c.raw, minAgeYears, now)
		if ok != c.wantOK {
			t.Errorf("%q: ok %v", c.raw, ok)
			continue
		}
		switch {
		case !ok:
		case c.want == "" && got != nil:
			t.Errorf("%q: %v", c.raw, got)
		case c.want != "" && (got == nil || got.Format("2006-01-02") != c.want):
			t.Errorf("%q: %v", c.raw, got)
		}
	}
}

func TestSameBirthDate(t *testing.T) {
	a, b := time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(1990, 1, 2, 0, 0, 0, 0, time.UTC)
	if !sameBirthDate(nil, nil) || sameBirthDate(&a, nil) || sameBirthDate(nil, &a) || sameBirthDate(&a, &b) || !sameBirthDate(&a, &a) {
		t.Fatal("comparison")
	}
}

func TestTheProfileSavesShowsExportsAndClearsABirthDate(t *testing.T) {
	ts, c, st := newAuthServer(t)
	signup(t, ts, c, "alice")
	form := func(birth string) url.Values {
		return url.Values{"username": {"alice"}, "email": {"alice@example.com"}, "birth_date": {birth}}
	}
	if r := post(t, c, ts.URL+"/u/1/profile", form("1985-03-09")); r.StatusCode != 303 {
		t.Fatalf("save: %d", r.StatusCode)
	}
	u, err := st.GetUser(context.Background(), 1)
	if err != nil || u.BirthDate == nil || u.BirthDate.Format("2006-01-02") != "1985-03-09" {
		t.Fatalf("stored: %v %v", u.BirthDate, err)
	}
	if _, b := body(t, c, ts.URL+"/u/1/settings"); !strings.Contains(b, `name="birth_date" value="1985-03-09"`) {
		t.Fatalf("settings form not filled:\n%s", b)
	}
	if _, b := body(t, c, ts.URL+"/u/1/export/profile"); !strings.Contains(b, `"birth_date": "1985-03-09"`) {
		t.Fatalf("the profile export lacks the birth date:\n%s", b)
	}
	// Saving the same day again changes nothing; a bad one is refused and keeps the old one.
	if r := post(t, c, ts.URL+"/u/1/profile", form("1985-03-09")); r.StatusCode != 303 {
		t.Fatalf("same day: %d", r.StatusCode)
	}
	for name, v := range map[string]string{"future": "2999-01-01", "too old": "1800-01-01", "too young": time.Now().UTC().Format("2006-01-02"), "garbage": "yesterday"} {
		r := post(t, c, ts.URL+"/u/1/profile", form(v))
		if r.StatusCode != 422 {
			t.Errorf("%s: %d", name, r.StatusCode)
		}
	}
	if u, _ := st.GetUser(context.Background(), 1); u.BirthDate == nil {
		t.Fatal("a refused save cleared the birth date")
	}
	if r := post(t, c, ts.URL+"/u/1/profile", form("")); r.StatusCode != 303 {
		t.Fatalf("clear: %d", r.StatusCode)
	}
	if u, _ := st.GetUser(context.Background(), 1); u.BirthDate != nil {
		t.Fatalf("not cleared: %v", u.BirthDate)
	}
}

// The profile is saved in steps; a birth date that cannot be stored is an error, not a quiet success.
func TestAProfileSaveFailsWhenTheBirthDateCannotBeStored(t *testing.T) {
	env := newAdminEnv(t)
	env.flaky.failOn("UpdateUserBirthDate")
	code, _ := env.do(t, "POST", "/u/1/profile", url.Values{"username": {"root"}, "email": {"root@example.com"}, "birth_date": {"1985-03-09"}})
	if code < 500 {
		t.Fatalf("a failed birth date write answered %d", code)
	}
	if u, _ := env.st.GetUser(context.Background(), 1); u.BirthDate != nil {
		t.Fatalf("stored anyway: %v", u.BirthDate)
	}
}
