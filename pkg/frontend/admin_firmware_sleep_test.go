package frontend

import (
	"html"
	"strings"
	"testing"
)

func TestTheFirmwarePageNamesOpenThingsAsTheSleepMatsPatch(t *testing.T) {
	fs := newScalesStack(t)
	fs.fail(answering(200, `{"days":0,"images":[{"sha256":"a","model":"WSM02","kind":"patched","origin":"patch","verified":"pinned","size":1,"storedAt":1,"checkable":true,"patcher":"OpenThings"}],"models":[],"jobs":[],"known":[],
	 "recipes":[{"model":"WSM02","modelLabel":"Sleep Analyzer (WSM02)","reference":"6201/ot129","label":"OpenThings build 129","description":"OpenThings' patch","stockVersion":6201,"version":129,"releaseStatus":"released","base":"stock","default":true,"stockStored":true,"stored":true},
	  {"model":"WSM02","modelLabel":"Sleep Analyzer (WSM02)","reference":"6201/ot105","label":"OpenThings build 105","stockVersion":6201,"version":105,"releaseStatus":"released","base":"stock","stockStored":true,"stored":false}]}`), "GET", "/admin/yow/firmware")
	body := html.UnescapeString(fs.get("/admin/firmware").body)
	contains(t, body, "Firmware recipes", "Sleep Analyzer (WSM02)", "OpenThings build 129", "OpenThings build 105",
		"Stock 6201: stored", `name="recipe" value="6201/ot105"`, "Build patched image", "Patch all")
	if strings.Contains(body, `value="6201/ot129"`) {
		t.Error("a stored build is offered again")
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
