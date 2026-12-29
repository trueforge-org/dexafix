package frontend

import (
	"strings"
	"testing"
)

func TestSleepSettingsReserveTheMatHostEvenWhenTrafficIsOff(t *testing.T) {
	fs := newScalesStack(t)
	save := func(path string, fields ...string) string {
		return fs.followed(fs.post("/admin/"+path, v(fields...))).body
	}
	contains(t, save("yow", "yow_host", "Scale.Example:443"), "YOW settings saved")
	contains(t, save("wsm02", "wsm02_host", "scale.example", "wsm02_enabled", "1"), "different host names")
	contains(t, save("wsm02", "wsm02_host", "https://mat.example"), "WSM02 DNS name")
	contains(t, save("wsm02", "wsm02_host", "Mat.Example", "wsm02_enabled", "1", "wsm02_live_target", "mat.example"), "live stream target")
	page := save("wsm02", "wsm02_host", "Mat.Example", "wsm02_enabled", "1", "wsm02_live_target", " 203.0.113.9 ")
	contains(t, page, `name="wsm02_enabled" value="1" checked`)
	contains(t, page, `name="wsm02_host" value="mat.example"`)
	contains(t, page, `name="wsm02_live_target" value="203.0.113.9:8446"`)
	page = save("wsm02", "wsm02_host", "")
	contains(t, page, `name="wsm02_host" value="mat.example"`)
	if strings.Contains(page, `name="wsm02_enabled" value="1" checked`) {
		t.Fatal("mat traffic still on")
	}
	for _, fields := range [][]string{{"yow_host", "MAT.example:8443"}, {"yow_public_origin", "https://mat.example"}} {
		page = save("yow", fields...)
		contains(t, page, "different host names")
		contains(t, page, `name="yow_host" value="Scale.Example:443"`)
	}
	contains(t, save("yow", "yow_host", "another.example"), "YOW settings saved")
	page = save("wsm02", "wsm02_host", "mat.example", "wsm02_enabled", "1", "wsm02_offer_updates", "1", "wsm02_public_origin", "https://mat.example")
	contains(t, page, `name="wsm02_offer_updates" value="1" checked`, `name="wsm02_public_origin" value="https://mat.example"`,
		`name="wsm02_update_129" value="1"`, `name="wsm02_update_105" value="1"`,
		"installs automatically on the next empty-bed check-in for mats on an older build")
	if strings.Contains(page, `name="wsm02_update_129" value="1" checked`) || strings.Contains(page, `name="wsm02_update_105" value="1" checked`) {
		t.Fatal("a version is checked by default")
	}
	page = save("wsm02", "wsm02_host", "mat.example", "wsm02_enabled", "1", "wsm02_offer_updates", "1", "wsm02_update_105", "1")
	contains(t, page, `name="wsm02_update_105" value="1" checked`)
	if strings.Contains(page, `name="wsm02_update_129" value="1" checked`) {
		t.Fatal("the target is checked when only 105 was selected")
	}
	contains(t, save("wsm02", "wsm02_host", "mat.example", "wsm02_enabled", "1", "wsm02_offer_updates", "1", "wsm02_update_999", "1"), "pinned patched WSM02")
	contains(t, save("wsm02", "wsm02_host", "mat.example", "wsm02_enabled", "1", "wsm02_offer_updates", "1", "wsm02_public_origin", "https://other.example"), "same host name")
	contains(t, save("wsm02", "wsm02_host", "mat.example", "wsm02_enabled", "1", "wsm02_offer_updates", "1", "wsm02_public_origin", "https://mat.example/x"), "public origin is an address")
}
