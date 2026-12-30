package frontend

import (
	"net/http"
	"strings"
	"testing"
)

func TestTheAdminPageManagesTheDeviceHostNames(t *testing.T) {
	fs := newScalesStack(t)
	page := fs.get("/admin/integrations")
	contains(t, page.body, "Default host", "Default public origin", "device host names", "named sites",
		"the host the reverse proxy serves that model's certificate by", "Sleep mat hostname",
		`id="device-host-settings"`, `action="/admin/yow/device-hosts"`, `name="device_host_WBS13"`, `maxlength="48"`,
		`placeholder="scales.example.com"`)
	if strings.Contains(page.body, `name="device_host_WSM02"`) {
		t.Error("the Sleep mat has a field of its own on the Device host names card")
	}
	// The card saves what was typed and shows the backend's message.
	page = fs.followed(fs.post("/admin/yow/device-hosts", v("device_host_WBS13", "wbs13.example.com", "device_host_WBS05", "  ", "unrelated", "x")))
	contains(t, page.body, "Device host names saved.", `name="device_host_WBS13" value="wbs13.example.com"`,
		`name="device_host_WBS05" value=""`, "Not in the default certificate")
	// Saving the YOW scales card does not clear the device host names and changes the placeholder.
	page = fs.followed(fs.post("/admin/yow", v("yow_enabled", "1", "yow_host", "scale.example", "yow_public_origin", "https://scale.example")))
	contains(t, page.body, "YOW settings saved.", `name="device_host_WBS13" value="wbs13.example.com"`, `placeholder="scale.example"`)
	// A clash with the default host is refused with the backend's message.
	page = fs.followed(fs.post("/admin/yow/device-hosts", v("device_host_WBS13", "scale.example")))
	contains(t, page.body, "different from each other", `name="device_host_WBS13" value="wbs13.example.com"`)
	// A malformed form is refused before the backend is asked.
	if res := fs.postRaw("/admin/yow/device-hosts", "device_host_WBS13=%zz"); res.code != http.StatusBadRequest {
		t.Errorf("a malformed form: %d %s", res.code, res.body)
	}
}

func TestTheDeviceHostCardNotesWhichHostsTheDefaultCertificateCovers(t *testing.T) {
	fs := newScalesStack(t)
	cert, key := selfSignedPEM(t, "scale.example", "wbs13.example.com")
	page := fs.followed(fs.post("/admin/yow", v("yow_enabled", "1", "yow_host", "scale.example", "yow_tls_cert", cert, "yow_tls_key", key)))
	contains(t, page.body, "YOW settings saved.")
	page = fs.followed(fs.post("/admin/yow/device-hosts", v("device_host_WBS13", "wbs13.example.com", "device_host_WBS04", "wbs04.example.com")))
	contains(t, page.body, `name="device_host_WBS13" value="wbs13.example.com"`, `name="device_host_WBS04" value="wbs04.example.com"`)
	if got := strings.Count(page.body, "Not in the default certificate"); got != 1 {
		t.Errorf("the note is shown %d times, want 1 (only for WBS04)", got)
	}
}
