package mainbackend

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/workers/builtin"
)

// redirectMsg is the message a redirect (to any page) carries, "" when the response is not a redirect.
func redirectMsg(t *testing.T, r *http.Response) string {
	t.Helper()
	if r.StatusCode != http.StatusSeeOther {
		return ""
	}
	loc, err := url.Parse(r.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return loc.Query().Get("msg")
}

// The permissions an administrator gives and the switches a user turns, through the pages: the
// daily Withings sync and the automatic send to Strength Level.
func TestTheAutomaticSyncPermissionsAndSwitchesWorkThroughThePages(t *testing.T) {
	ctx := context.Background()
	ts, admin, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, admin, "alice") // the first account is the administrator
	bob := noRedirectClient()
	signup(t, ts, bob, "bob") // id 2

	enabled := func(on bool) url.Values {
		if on {
			return url.Values{"enabled": {"1"}}
		}
		return url.Values{"enabled": {"0"}}
	}
	t.Run("a user cannot give themselves a permission", func(t *testing.T) {
		for _, path := range []string{"withings-auto", "withings-verbose", "strengthlevel-push"} {
			if r := post(t, bob, ts.URL+"/admin/users/2/"+path, enabled(true)); r.StatusCode != http.StatusNotFound {
				t.Errorf("%s as a user: %d", path, r.StatusCode)
			}
		}
	})
	t.Run("a switch that was not allowed says so and changes nothing", func(t *testing.T) {
		if r := post(t, bob, ts.URL+"/u/2/withings/auto", enabled(true)); r.StatusCode != http.StatusSeeOther || !strings.Contains(redirectMsg(t, r), "not enabled") || !strings.HasPrefix(r.Header.Get("Location"), "/u/2/add?") {
			t.Fatalf("withings auto: %d %q", r.StatusCode, r.Header.Get("Location"))
		}
		if r := post(t, bob, ts.URL+"/u/2/strengthlevel/push", enabled(true)); r.StatusCode != http.StatusSeeOther || !strings.Contains(redirectMsg(t, r), "not enabled") {
			t.Fatalf("strength level push: %d %q", r.StatusCode, r.Header.Get("Location"))
		}
		if u, _ := st.GetUser(ctx, 2); u.WithingsAuto || u.StrengthLevelPush {
			t.Fatalf("a switch was turned on without permission: %+v", u)
		}
	})
	t.Run("the push cannot be allowed before Strength Level sync", func(t *testing.T) {
		r := post(t, admin, ts.URL+"/admin/users/2/strengthlevel-push", enabled(true))
		if got := redirectMsg(t, r); got != "Enable Strength Level sync for bob first." {
			t.Fatalf("allowing the push: %d %q", r.StatusCode, got)
		}
	})
	t.Run("an administrator allows both and the user switches them on and off", func(t *testing.T) {
		if r := post(t, admin, ts.URL+"/admin/users/2/strengthlevel", enabled(true)); r.StatusCode != http.StatusSeeOther {
			t.Fatalf("allowing Strength Level: %d", r.StatusCode)
		}
		if got := redirectMsg(t, post(t, admin, ts.URL+"/admin/users/2/withings-auto", enabled(true))); !strings.Contains(got, "bob may now switch on the daily Withings sync") {
			t.Fatalf("allowing the daily sync: %q", got)
		}
		if got := redirectMsg(t, post(t, admin, ts.URL+"/admin/users/2/strengthlevel-push", enabled(true))); !strings.Contains(got, "bob may now switch on the automatic send") {
			t.Fatalf("allowing the push: %q", got)
		}
		if got := redirectMsg(t, post(t, bob, ts.URL+"/u/2/withings/auto", enabled(true))); !strings.Contains(got, "fetched from Withings every day") {
			t.Fatalf("switching the daily sync on: %q", got)
		}
		if got := redirectMsg(t, post(t, bob, ts.URL+"/u/2/strengthlevel/push", enabled(true))); !strings.Contains(got, "sent to Strength Level") {
			t.Fatalf("switching the push on: %q", got)
		}
		if u, _ := st.GetUser(ctx, 2); !u.WithingsAuto || !u.StrengthLevelPush {
			t.Fatalf("the switches are not on: %+v", u)
		}
		if got := redirectMsg(t, post(t, bob, ts.URL+"/u/2/withings/auto", enabled(false))); !strings.Contains(got, "no longer fetched automatically") {
			t.Fatalf("switching the daily sync off: %q", got)
		}
		if r := post(t, bob, ts.URL+"/u/2/strengthlevel/push", enabled(false)); r.StatusCode != http.StatusSeeOther {
			t.Fatalf("switching the push off: %d", r.StatusCode)
		}
		if u, _ := st.GetUser(ctx, 2); u.WithingsAuto || u.StrengthLevelPush || !u.WithingsAutoAllowed || !u.StrengthLevelPushAllowed {
			t.Fatalf("after switching off: %+v", u)
		}
	})
	t.Run("an administrator takes the permissions away", func(t *testing.T) {
		if got := redirectMsg(t, post(t, admin, ts.URL+"/admin/users/2/withings-auto", enabled(false))); !strings.Contains(got, "daily Withings sync is off for bob") {
			t.Fatalf("forbidding the daily sync: %q", got)
		}
		if got := redirectMsg(t, post(t, admin, ts.URL+"/admin/users/2/strengthlevel-push", enabled(false))); !strings.Contains(got, "automatic send to Strength Level is off for bob") {
			t.Fatalf("forbidding the push: %q", got)
		}
		if u, _ := st.GetUser(ctx, 2); u.WithingsAutoAllowed || u.StrengthLevelPushAllowed {
			t.Fatalf("the permissions are still there: %+v", u)
		}
	})
	t.Run("a user that does not exist is not found", func(t *testing.T) {
		for _, path := range []string{"withings-auto", "withings-verbose", "strengthlevel-push"} {
			if r := post(t, admin, ts.URL+"/admin/users/999/"+path, enabled(true)); r.StatusCode != http.StatusNotFound {
				t.Errorf("%s for nobody: %d", path, r.StatusCode)
			}
		}
	})
}
