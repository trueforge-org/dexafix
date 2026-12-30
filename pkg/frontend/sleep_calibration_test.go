package frontend

import (
	"net/http"
	"strings"
	"testing"
)

func TestTheSleepCalibrationPageStates(t *testing.T) {
	fs := newScalesStack(t)
	path := "/users/1/households/2/sleep/3/calibration"
	page := func(state string) string {
		t.Helper()
		fs.fail(answering(200, state), "GET", path)
		res := fs.get("/u/1/households/2/sleep/3/calibration")
		if res.code != http.StatusOK {
			t.Fatalf("page: %d %s", res.code, res.body)
		}
		return res.body
	}
	contains(t, page(`{"available":false}`), "Calibration is unavailable", "without support for Withings Sleep mats")
	contains(t, page(`{"available":true,"enrolled":false}`), "not enrolled yet")
	contains(t, page(`{"available":true,"enrolled":true,"enabled":false}`), "Sleep mat traffic is turned off")
	contains(t, page(`{"available":true,"enrolled":true,"enabled":true,"configured":false}`), "live stream is not configured")
	contains(t, page(`{"available":true,"enrolled":true,"enabled":true,"configured":true,"supported":false,"firmware":105}`),
		"firmware build 105", "build 104 or newer")
	body := page(`{"available":true,"enrolled":true,"enabled":true,"configured":true,"supported":true,"label":"Bed","firmware":129,
		"stored":{"enabled":true,"entry":310,"score":450,"exit_ticks":15},
		"session":{"state":"empty","empty_frames":12,"required_frames":50,"required_seconds":10}}`)
	contains(t, body, "not a medical diagnosis", "Stored limits", "310 (0.01 mmHg)", "Step 1 of 2",
		"12", "Stop session", "I am lying on the mat: measure", `href="/u/1/households/2/sleep/3">`)
	applying := page(`{"available":true,"enrolled":true,"enabled":true,"configured":true,"supported":true,
		"session":{"state":"applying","limits":{"enabled":true,"entry":310,"score":450,"exit_ticks":15}}}`)
	contains(t, applying, "Waiting for the mat to confirm", "Queued: entry 310")
	failed := page(`{"available":true,"enrolled":true,"enabled":true,"configured":true,"supported":true,
		"session":{"state":"failed","error":"The empty and occupied measurements did not separate."}}`)
	contains(t, failed, "Session failed", "did not separate", "Start calibration session")
	fs.fail(answering(400, `{"code":"invalid","message":"The calibration page is not available."}`), "GET", path)
	res := fs.get("/u/1/households/2/sleep/3/calibration")
	if res.code != http.StatusBadRequest || !strings.Contains(res.body, "calibration page is not available") {
		t.Errorf("failed page data: %d %s", res.code, res.body)
	}
}
