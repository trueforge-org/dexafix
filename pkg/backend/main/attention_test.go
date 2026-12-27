package mainbackend

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/frontend"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

func (r *devRig) attention(p person) apiclient.Attention {
	r.t.Helper()
	a, err := r.api.Attention(p.ctx, p.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	return a
}

// Over a real TCP split: the badge counts what the person's own Scales and Households pages show.
func TestAttentionCountsWhatTheScalesAndHouseholdsPagesShow(t *testing.T) {
	r, alex, sam, _ := home(t)
	ctx := context.Background()
	pat := r.person("pat")
	r.invite(alex, "pat")
	r.park("a", devNow, 61, sam)
	// A pointer on a scale that is not of a household of sam is not on the Scales page.
	other := r.enroll("WBS13", hallMAC, "Hall").ID
	if err := r.st.AddUnattributedRef(ctx, models.UnattributedRef{ID: 900, DeviceID: other, MeasuredAt: devNow, Candidates: []int64{sam.ID}}); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"one", "two"} {
		if _, err := r.st.AddDeviceNotice(ctx, models.DeviceNotice{UserID: sam.ID, DeviceID: r.scale, Kind: "test", Text: text}); err != nil {
			t.Fatal(err)
		}
	}

	check := func(p person) apiclient.Attention {
		t.Helper()
		devices, err := r.api.Devices(p.ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		households, err := r.api.Households(p.ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		shown := apiclient.Attention{Invites: len(households.Invites), WeighIns: len(devices.Unassigned)}
		for _, n := range devices.Notices {
			if !n.Read && n.Kind != auditHouseholdInvite {
				shown.Notices++
			}
		}
		got := r.attention(p)
		if got != shown {
			t.Errorf("%s: counted %+v, the pages show %+v", p.Username, got, shown)
		}
		return got
	}
	if got := check(sam); got.WeighIns != 1 || got.Notices != 2 || got.Invites != 0 {
		t.Errorf("sam: %+v", got)
	}
	if got := check(pat); got.Invites != 1 || got.WeighIns != 0 || got.Notices != 0 {
		t.Errorf("pat: %+v", got)
	}
	if _, err := r.api.DeviceNoticesMarkRead(sam.ctx, sam.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got := check(sam); got.Notices != 0 {
		t.Errorf("read notices still count: %+v", got)
	}

	if _, err := r.api.Attention(sam.ctx, alex.ID); apiclient.StatusOf(err) != http.StatusNotFound {
		t.Errorf("another user's counts: %v", err)
	}
	if _, err := r.api.Attention(context.Background(), sam.ID); apiclient.StatusOf(err) != http.StatusUnauthorized {
		t.Errorf("without a session: %v", err)
	}

	for _, table := range []string{"household_members", "shared_devices", "unattributed_refs", "device_notices"} {
		t.Run("without the table "+table, func(t *testing.T) {
			breakTable(t, r.st, table)
			defer func() {
				if err := r.st.ExecForTests(ctx, "ALTER TABLE "+table+"_gone RENAME TO "+table); err != nil {
					t.Fatal(err)
				}
			}()
			if _, err := r.api.Attention(sam.ctx, sam.ID); !errors.Is(err, apiclient.ErrUnavailable) {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestThePagesShowTheBadgeAndTheMenuOpensTheOnlyHousehold(t *testing.T) {
	r, _, sam, _ := home(t)
	f, err := frontend.NewFrontend(r.api)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	f.DisableLimits()
	ts := httptest.NewServer(f.Handler())
	t.Cleanup(ts.Close)
	c := noRedirectClient()
	c.Transport = cookieTransport{&http.Cookie{Name: sessionCookie, Value: "session-of-sam-0123456789abcdef"}}
	base := "/u/" + strconv.FormatInt(sam.ID, 10)

	r.park("a", devNow, 61, sam)
	_, page := body(t, c, ts.URL+base+"/estimates")
	shows(t, page, `hx-get="`+base+`/attention"`, `href="`+base+`/households?open=1"`)
	_, badge := body(t, c, ts.URL+base+"/attention")
	shows(t, badge, "1 item needs attention")

	house := base + "/households/" + strconv.FormatInt(r.house, 10)
	resp, err := c.Get(ts.URL + base + "/households?open=1")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != house {
		t.Fatalf("the menu link: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	_, page = body(t, c, ts.URL+house)
	shows(t, page, `href="`+base+`/households">`)
	if _, page = body(t, c, ts.URL+base+"/households"); !strings.Contains(page, "Your households") {
		t.Error("the plain list is not shown")
	}
}
