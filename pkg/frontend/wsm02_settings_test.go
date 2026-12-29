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
}
