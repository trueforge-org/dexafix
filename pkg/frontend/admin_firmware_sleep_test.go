package frontend

import (
	"html"
	"strings"
	"testing"
)

func TestTheFirmwarePageNamesOpenThingsAsTheSleepMatsPatch(t *testing.T) {
	fs := newScalesStack(t)
	mat := func(sha, class string) string {
		return `{"sha256":"` + sha + `","model":"WSM02","kind":"patched","origin":"patch","verified":"pinned","size":1,"storedAt":1,"checkable":true,"patcher":"OpenThings",` +
			`"check":{"jobId":"j","at":1,"state":"succeeded","classification":"` + class + `"}}`
	}
	fs.fail(answering(200, `{"days":0,"images":[`+mat("a", "known_release")+`,`+mat("b", "custom")+`,`+mat("c", "known_stock")+`],"models":[],"jobs":[],
	 "sleep":[{"model":"WSM02","label":"Sleep Analyzer (WSM02)","patcher":"OpenThings","stockVersion":6201,"stockStored":true,
	  "builds":[{"version":129,"recipe":"6201/ot129","target":true,"stored":true},{"version":105,"recipe":"6201/ot105","target":false,"stored":false}]}]}`), "GET", "/admin/yow/firmware")
	body := html.UnescapeString(fs.get("/admin/firmware").body)
	contains(t, body, `id="sleep"`, "Sleep Analyzer (WSM02)", "6201: stored", "129 (target): stored", "105 (fallback): not stored",
		"patched by this server (OpenThings patch)", "A known OpenThings build (", "Not a known stock image or OpenThings build (", "Known stock firmware (",
		`name="recipe" value="6201/ot105"`, "Build OpenThings 105", "Patch all")
	if strings.Contains(body, `value="6201/ot129"`) || strings.Contains(body, "A known YOW release") {
		t.Error("a stored build is offered again, or the mat's image is called YOW's")
	}
}

func TestTheFirmwarePatchFormSendsTheBuildOfASleepMat(t *testing.T) {
	fs := newScalesStack(t)
	var sent []string
	fs.fail(recording(&sent, 200, `{"message":"Queued.","jobId":"j"}`), "POST", "/admin/yow/firmware/patch")
	if res := fs.post("/admin/firmware/patch", v("mode", "one", "model", "WSM02", "recipe", "6201/ot105")); !flashed(res, "/admin/firmware", "Queued.") {
		t.Fatalf("%d %q", res.code, res.header.Get("Location"))
	}
	if want := `/internal/v1/admin/yow/firmware/patch {"mode":"one","model":"WSM02","recipe":"6201/ot105"}`; len(sent) != 1 || strings.TrimSpace(sent[0]) != want {
		t.Errorf("sent %q, want %q", sent, want)
	}
}
