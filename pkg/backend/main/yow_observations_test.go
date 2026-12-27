package mainbackend

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

func TestScaleObservationsRecordOnlyIdentifiedScalesAndAreAdminOnly(t *testing.T) {
	r := newOwnerRig(t, nil)
	finder := r.person("finder", true)
	home := r.household("Home", finder)
	p := finder.panel(r.bridgeNode, home.ID)
	sim, _ := r.bridge()
	finder.pair(r.bridgeNode, sim, home.ID)
	r.serve(sim)
	p.connected()

	api := splitClient(t, r.api)
	admin := r.root().ctx()
	list := func() apiclient.YOWScaleObservationsPage {
		t.Helper()
		page, err := api.AdminYOWScaleObservations(admin, "")
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	found := p.run("device.scan.start", map[string]any{"model": "WBS06"})["result"].(map[string]any)["candidates"].([]any)
	p.device = found[0].(map[string]any)["deviceId"].(string)
	if page := list(); len(page.Rows) != 0 {
		t.Fatal("scan candidates were recorded")
	}
	p.gen = p.run("device.connect", nil)["result"].(map[string]any)["connectionGeneration"]
	if page := list(); len(page.Rows) != 0 {
		t.Fatal("a connection without a probe was recorded")
	}
	probe := p.run("device.probe", nil)
	identity, ok := probe["result"].(map[string]any)
	if !ok {
		t.Fatalf("probe failed: %v", probe)
	}
	page := list()
	if len(page.Rows) != 1 || page.Next != 0 {
		t.Fatalf("unexpected page: %+v", page)
	}
	row := page.Rows[0]
	if row.Finder != "finder" || row.Model != "WBS13" || row.MAC != flowMACRaw || row.Name != identity["name"] ||
		row.Transport != "ble" || row.Supported == nil || !*row.Supported || row.Firmware == nil ||
		row.Hardware == nil || row.Bootloader == nil || row.Rescue == nil || row.ObservedAt <= 0 {
		t.Fatalf("unexpected observation: %+v", row)
	}

	for _, tc := range []struct {
		ctx          context.Context
		cursor, code string
	}{
		{context.Background(), "", apiclient.CodeUnauthorized},
		{finder.ctx(), "", apiclient.CodeForbidden},
		{admin, "broken", apiclient.CodeInvalid},
		{admin, "0", apiclient.CodeInvalid},
	} {
		if _, err := api.AdminYOWScaleObservations(tc.ctx, tc.cursor); !apiclient.IsCode(err, tc.code) {
			t.Errorf("want %s, got %v", tc.code, err)
		}
	}

	path := "/admin/scale-observations"
	c := noRedirectClient()
	for _, tc := range []struct {
		cookie string
		status int
	}{{"", http.StatusSeeOther}, {finder.token, http.StatusNotFound}, {bridgeSession, http.StatusOK}} {
		req, _ := http.NewRequest("GET", r.web.URL+path, nil)
		if tc.cookie != "" {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: tc.cookie})
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		text := readBody(res)
		if res.StatusCode != tc.status || res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("browser status/cache: %d / %q", res.StatusCode, res.Header.Get("Cache-Control"))
		}
		for _, value := range []string{flowMACRaw, "<td>finder</td>", "<td>Supported</td>", fmt.Sprintf("<td>%d</td>", *row.Firmware)} {
			if strings.Contains(text, value) != (tc.status == http.StatusOK) {
				t.Errorf("status %d: unexpected visibility of %q", res.StatusCode, value)
			}
		}
		if strings.Contains(text, flowSecret) || strings.Contains(text, "secretAvailable") {
			t.Fatal("probe secrets or raw fields reached the inventory")
		}
	}

	if err := r.st.ExecForTests(admin, "DROP TABLE yow_scale_observations"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.AdminYOWScaleObservations(admin, ""); err == nil {
		t.Error("inventory failure was hidden")
	}
	if p.run("device.probe", nil)["kind"] != "result" {
		t.Error("inventory write failure blocked the setup wizard")
	}
}
