package frontend

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const sleepMaintenancePageJSON = `{"devices":[{"device_id":3,"mac":"001122AABBCC","label":"Bed","time_zone":"UTC","enabled":true,"firmware":129,"bootloader":6,"state":"active","last_secure":true,"household_id":2,"household":"Home","members":[],"sleepers":[],"maintenance":{"wifi":"queued","bluetooth":"rejected","bluetooth_code":3,"can_wifi":true,"can_rekey":true,"can_command":true}}],"from":"2026-03-01T00:00:00Z","to":"2026-03-02T00:00:00Z"}`

func TestTheSleepDevicePageShowsMaintenanceStatusAndForms(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(http.StatusOK, sleepMaintenancePageJSON), "GET", "/admin/sleep")
	res := fs.get("/admin/sleep/3")
	if res.code != http.StatusOK {
		t.Fatalf("page: %d %s", res.code, res.body)
	}
	contains(t, res.body,
		`action="/admin/sleep/3/maintenance"`, `name="ssid"`, `name="password"`, `value="wifi"`,
		`value="rekey"`, `value="reboot"`, `value="ble"`,
		"Queued; waiting for a secure check-in with the bed empty.",
		"Bluetooth key rotation failed (code 3)")
	fs.fail(answering(http.StatusOK, `{"message":"Wi-Fi change queued. Keep the bed empty until the mat reports the result."}`), "POST", "/admin/sleep/3/maintenance")
	page := fs.followed(fs.post("/admin/sleep/3/maintenance", url.Values{
		"action": {"wifi"}, "ssid": {"NewNet"}, "password": {"newpassword1"},
	}))
	contains(t, page.body, "Wi-Fi change queued")
	fs.fail(answering(http.StatusBadRequest, `{"code":"invalid","message":"Enter a password of 8 to 64 bytes, or leave it empty for an open network."}`), "POST", "/admin/sleep/3/maintenance")
	page = fs.followed(fs.post("/admin/sleep/3/maintenance", url.Values{"action": {"wifi"}, "ssid": {"NewNet"}, "password": {"short"}}))
	contains(t, page.body, "8 to 64 bytes")
}

func TestHouseholdSleepMaintenanceRefusesStepUpAndRedirects(t *testing.T) {
	fs := newFaultStack(t)
	path := "/u/1/households/2/sleep/3/maintenance"
	fs.fail(answering(http.StatusOK, `{"message":"Bluetooth key rotation queued."}`), "POST", "/users/1/households/2/sleep/3/maintenance")
	res := fs.post(path, url.Values{"action": {"rekey"}})
	if res.code != http.StatusSeeOther || !strings.HasPrefix(res.header.Get("Location"), "/u/1/households/2/sleep/3?msg=") {
		t.Fatalf("maintenance redirect: %d %s %v", res.code, res.header.Get("Location"), res)
	}
	fs.fail(answering(http.StatusForbidden, `{"code":"step_up_required","message":"enter a verification code first"}`), "POST", "/users/1/households/2/sleep/3/maintenance")
	res = fs.post(path, url.Values{"action": {"rekey"}})
	if res.code != http.StatusSeeOther || res.header.Get("Location") != "/u/1/households/2/verify?back=sleep&device=3" {
		t.Fatalf("step-up redirect: %d %v", res.code, res.header.Get("Location"))
	}
}
