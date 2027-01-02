package frontend

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"html"
	"math/big"
	"mime/multipart"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

// upload posts a multipart form to the page of the signed-in administrator.
func (fs *faultStack) upload(path string, fields map[string]string, files map[string][]byte) result {
	fs.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, val := range fields {
		if err := mw.WriteField(k, val); err != nil {
			fs.t.Fatal(err)
		}
	}
	for k, data := range files {
		part, err := mw.CreateFormFile(k, k+".bin")
		if err != nil {
			fs.t.Fatal(err)
		}
		if _, err := part.Write(data); err != nil {
			fs.t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		fs.t.Fatal(err)
	}
	req, _ := http.NewRequest("POST", fs.web.URL+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return fs.do(req)
}

// storeImage puts an image in the store of a stack with YOW tables and returns its hash.
func (f *faultStack) storeImage(data string) string {
	f.t.Helper()
	sum := sha256.Sum256([]byte(data))
	sha := hex.EncodeToString(sum[:])
	err := yowstore.NewSQL(f.store.DB(), f.store.Sealer()).PutFirmware(context.Background(), yowstore.Firmware{
		SHA256: sha, Model: "WBS06", Version: 1181, Kind: yowstore.FirmwareStock, Origin: yowstore.OriginURL, Verified: "none",
		SourceURL: "https://cdnfw.withings.net/a.bin", StoredAt: time.Now(), StoredBy: 1, Data: []byte(data),
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return sha
}

func TestTheFirmwarePageStartsWithTheImageLibrary(t *testing.T) {
	body := newScalesStack(t).get("/admin/firmware").body
	contains(t, body, `<nav aria-label="Firmware sections">`, `href="#images">Stored images`,
		`href="#recipes">Recipes`, `href="#downloads">Jobs`, `href="#store">Settings`)
	before, library, ok := strings.Cut(body, `id="images" aria-labelledby="firmware-images-title">`)
	if !ok || strings.Contains(before, `id="store"`) {
		t.Fatal("the stored images region does not precede settings")
	}
	library, _, _ = strings.Cut(library, `</section>`)
	contains(t, library, "No image is stored", `href="#fetch">Fetch firmware`, `href="#upload">Upload firmware`)
	for _, id := range []string{"images", "recipes", "sleep", "downloads", "store"} {
		if strings.Contains(body, `href="#`+id+`"`) && !strings.Contains(body, `id="`+id+`"`) {
			t.Errorf("the navigation links to the missing section %q", id)
		}
	}
}

func TestAnAdministratorKeepsTheFirmwareStore(t *testing.T) {
	fs := newScalesStack(t)
	// There is no switch for the store any more: only how long an image is kept.
	if body := fs.get("/admin/firmware").body; strings.Contains(body, `name="store"`) || strings.Contains(body, "Turn the store on") {
		t.Error("the page still offers to turn the store off")
	}
	page := fs.followed(fs.post("/admin/firmware/settings", v("days", "90")))
	contains(t, page.body, "The firmware settings were saved.")
	page = fs.get("/admin/firmware")
	contains(t, page.body, "No image is stored", "No job was asked for", "Body Smart (WBS13)", "not possible",
		"No model has a scale's MAC address and secret saved yet")
	if strings.Contains(page.body, "Model on file") {
		t.Error("a lookup is offered with no scale on file")
	}

	page = fs.followed(fs.post("/admin/firmware/settings", v("days", "30")))
	contains(t, page.body, "The firmware settings were saved.", `value="30"`)
	for _, days := range []string{"", "soon"} {
		contains(t, fs.followed(fs.post("/admin/firmware/settings", v("days", days))).body, "The number of days is a whole number.")
	}

	sha := fs.storeImage("an image")
	fs.followed(fs.post("/admin/scales/enroll", enrolForm(strings.Replace(scaleRecord, "%d", itoa(nowUnix()-5), 1))))
	page = fs.get("/admin/firmware")
	contains(t, page.body, "WBS06", "1181", "Not verified</span>", "1 KiB", sha[:8], "https://cdnfw.withings.net/a.bin", "root",
		`href="/admin/firmware/`+sha+`"`)

	res := fs.get("/admin/firmware/" + sha)
	if res.code != http.StatusOK || res.body != "an image" || res.header.Get("Content-Type") != "application/octet-stream" ||
		res.header.Get("Content-Disposition") != `attachment; filename=wbs06_1181_stock_`+sha[:8]+".bin" ||
		res.header.Get("Content-Length") != "8" || !strings.Contains(res.header.Get("Cache-Control"), "no-store") {
		t.Fatalf("%d %q %v", res.code, res.body, res.header)
	}
	for _, p := range []string{"/admin/firmware/nope", "/admin/firmware/" + strings.Repeat("0", 64)} {
		if res := fs.get(p); res.code != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.code)
		}
	}
	if res := fs.anonymous("GET", "/admin/firmware/"+sha, nil); res.code == http.StatusOK {
		t.Fatal("an anonymous visitor got an image")
	}

	contains(t, fs.followed(fs.post("/admin/firmware/fetch", v("mode", "pinned", "model", "WBS06"))).body, "Turn YOW scales on first.")
	fs.followed(fs.post("/admin/yow", v("yow_enabled", "1")))
	// Without a worker a fetch is refused with a reason; the secret that was typed is nowhere after.
	const secret = "feedfacefeedface"
	lookup := v("mode", "lookup", "mac", "02:00:00:00:00:22", "secret", secret, "model_code", "WBS06", "version", "1")
	res = fs.post("/admin/firmware/fetch", lookup)
	if strings.Contains(res.header.Get("Location"), secret) {
		t.Fatal("the secret is in the address")
	}
	page = fs.followed(res)
	contains(t, page.body, "No yow-firmware worker is running.")
	if strings.Contains(page.body, secret) {
		t.Fatal("the secret is on the page")
	}
	for _, field := range []string{"scale", "version", "manufacturer"} {
		contains(t, fs.followed(fs.post("/admin/firmware/fetch", v(field, "x"))).body, "are whole numbers")
	}

	del := "/admin/firmware/" + sha + "/delete"
	contains(t, fs.get("/admin/firmware").body, `data-confirm="Delete this firmware image? This cannot be undone."`)
	contains(t, fs.followed(fs.post(del, nil)).body, "The firmware image was deleted.", "No image is stored")
	if res := fs.post("/admin/firmware/nope/delete", nil); res.code != http.StatusNotFound {
		t.Errorf("%d", res.code)
	}
}

func TestAnAdministratorKeepsAScalesLookupSettings(t *testing.T) {
	fs := newScalesStack(t)
	key := must.Value(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: must.Value(x509.CreateCertificate(rand.Reader, tpl, tpl, key.Public(), key))}))
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: must.Value(x509.MarshalECPrivateKey(key))}))

	body := fs.get("/admin/firmware").body
	contains(t, body, "needs a client certificate", "Add lookup settings",
		"No model has a scale's MAC address and secret saved yet")
	before, lookup, ok := strings.Cut(body, `id="lookup" aria-labelledby="firmware-lookup-title">`)
	if !ok || !strings.Contains(before, `id="fetch"`) || strings.Contains(before, `action="/admin/firmware/client-cert"`) {
		t.Fatal("lookup credentials do not belong to the fetch region")
	}
	lookup, _, _ = strings.Cut(lookup, `</section>`)
	contains(t, lookup, "Ask Withings", `action="/admin/firmware/client-cert" enctype="multipart/form-data"`,
		`name="model" value="WBS13"`, `name="cert_file"`, `name="key_file"`, `name="cert_pem"`,
		`name="key_pem"`, `name="mac"`, `type="password" name="secret"`)
	// Pasting the PEM pair still works, in the old form post and in the page's multipart form.
	page := fs.followed(fs.post("/admin/firmware/client-cert", v("model", "WBS13", "cert_pem", certPEM, "key_pem", keyPEM)))
	contains(t, page.body, "The lookup settings were saved.", "Change lookup settings", "Remove lookup settings")
	if strings.Contains(page.body, "PRIVATE KEY-----\nM") {
		t.Error("the page holds the key")
	}
	page = fs.followed(fs.upload("/admin/firmware/client-cert", map[string]string{"model": "WBS13", "cert_pem": certPEM, "key_pem": keyPEM}, nil))
	contains(t, page.body, "The lookup settings were saved.")

	// A certificate as DER and a key as the 32-byte Ed25519 seed of DBLIB item 0x12C.
	pub, priv := must.Value2(ed25519.GenerateKey(rand.Reader))
	edTpl := &x509.Certificate{SerialNumber: big.NewInt(2), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	edDER := must.Value(x509.CreateCertificate(rand.Reader, edTpl, edTpl, pub, priv))
	edKey := must.Value(x509.MarshalPKCS8PrivateKey(priv))
	edPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: edDER})
	edKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: edKey})
	for _, files := range []map[string][]byte{
		{"cert_file": edDER, "key_file": priv.Seed()},
		{"cert_file": edPEM, "key_file": edKeyPEM},
		{"cert_file": edDER, "key_file": edKey},
	} {
		page = fs.followed(fs.upload("/admin/firmware/client-cert", map[string]string{"model": "WBS13"}, files))
		contains(t, page.body, "The lookup settings were saved.")
	}

	// A model that needs no certificate: the MAC address and secret alone, and it is offered for a lookup.
	page = fs.followed(fs.upload("/admin/firmware/client-cert", map[string]string{"model": "WBS06", "mac": "02:00:00:00:00:02", "secret": "0123456789abcdef"}, nil))
	contains(t, page.body, "The lookup settings were saved.", "scale 020000000002 saved", "Model on file", `<option value="WBS06">`)
	if strings.Contains(page.body, "0123456789abcdef") {
		t.Error("the secret is on the page")
	}

	caKey := must.Value(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	caTpl := &x509.Certificate{SerialNumber: big.NewInt(3), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER := must.Value(x509.CreateCertificate(rand.Reader, caTpl, caTpl, caKey.Public(), caKey))
	caKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: must.Value(x509.MarshalECPrivateKey(caKey))})
	for _, c := range []struct {
		name   string
		fields map[string]string
		files  map[string][]byte
		want   string
	}{
		{"not a certificate", map[string]string{"model": "WBS13"}, map[string][]byte{"cert_file": []byte("nonsense")}, "That file is not a PEM or DER certificate."},
		{"a key as the certificate", map[string]string{"model": "WBS13"}, map[string][]byte{"cert_file": edKeyPEM}, "That file is not a PEM or DER certificate."},
		{"not a key", map[string]string{"model": "WBS13"}, map[string][]byte{"cert_file": edDER, "key_file": []byte("nonsense")}, "That file is not a PEM or DER private key"},
		{"a certificate as the key", map[string]string{"model": "WBS13"}, map[string][]byte{"cert_file": edDER, "key_file": edPEM}, "That file is not a PEM or DER private key"},
		{"too large", map[string]string{"model": "WBS13"}, map[string][]byte{"cert_file": bytes.Repeat([]byte("a"), 65<<10)}, "A file of the lookup settings is too large."},
		{"missing key", map[string]string{"model": "WBS13"}, map[string][]byte{"cert_file": edDER}, "not a valid client certificate"},
		{"a CA", map[string]string{"model": "WBS13"}, map[string][]byte{"cert_file": caDER, "key_file": caKeyPEM}, "certificate authority"},
		{"one of MAC and secret", map[string]string{"model": "WBS13", "mac": "02:00:00:00:00:05"}, nil, "Give both the scale"},
		{"bad MAC", map[string]string{"model": "WBS13", "mac": "nope", "secret": "0123456789abcdef"}, nil, "Give a MAC address and a secret of 16 hexadecimal characters."},
		{"nothing", map[string]string{"model": "WBS05"}, nil, "Give the client certificate and its key"},
	} {
		t.Run(c.name, func(t *testing.T) {
			contains(t, fs.followed(fs.upload("/admin/firmware/client-cert", c.fields, c.files)).body, c.want)
		})
	}
	for _, body := range []string{
		"--b\r\nbroken",
		"--b\r\nContent-Disposition: form-data; name=\"model\"\r\n\r\nWBS13",
	} {
		req, _ := http.NewRequest("POST", fs.web.URL+"/admin/firmware/client-cert", strings.NewReader(body))
		req.Header.Set("Content-Type", "multipart/form-data; boundary=b")
		contains(t, fs.followed(fs.do(req)).body, "The lookup settings could not be read.")
	}
	req, _ := http.NewRequest("POST", fs.web.URL+"/admin/firmware/client-cert", strings.NewReader("x"))
	req.Header.Set("Content-Type", "multipart/form-data")
	contains(t, fs.followed(fs.do(req)).body, "The lookup settings could not be read.")

	page = fs.followed(fs.post("/admin/firmware/client-cert/WBS13/delete", nil))
	contains(t, page.body, "The lookup settings were removed.", "Add lookup settings")
}

func TestTheFirmwareFormsSendWhatWasTypedAndShowTheJobs(t *testing.T) {
	fs := newScalesStack(t)
	var sent []string
	fs.fail(recording(&sent, 200, `{"message":"The download was queued.","jobId":"j"}`), "POST", "/admin/yow/firmware/fetch")
	for _, c := range []struct {
		form url.Values
		body string
	}{
		{v("mode", "pinned", "model", "WBS06"), `{"mode":"pinned","model":"WBS06"}`},
		{v("mode", "url", "model", "New", "url", "https://cdnfw.withings.net/x"), `{"mode":"url","model":"New","url":"https://cdnfw.withings.net/x"}`},
		{v("mode", "lookup", "model", "WBS13"), `{"mode":"lookup","model":"WBS13"}`},
		{v("mode", "lookup", "scale", "3", "version", "7", "manufacturer", "9"), `{"mode":"lookup","scaleId":3,"currentFirmware":7,"manufacturerId":9}`},
		{v("mode", "lookup", "mac", " aa ", "secret", " bb ", "model_code", " cc "), `{"mode":"lookup","mac":"aa","secret":"bb","modelCode":"cc"}`},
	} {
		sent = nil
		if res := fs.post("/admin/firmware/fetch", c.form); !flashed(res, "/admin/firmware", "The+download+was+queued.") {
			t.Fatalf("%q", res.header.Get("Location"))
		}
		if want := "/internal/v1/admin/yow/firmware/fetch " + c.body; len(sent) != 1 || sent[0] != want {
			t.Errorf("sent %q, want %q", sent, want)
		}
	}
	fs.fail(answering(200, `{"days":0,"images":[{"sha256":"ab","model":"X","kind":"patched","origin":"bridge","verified":"pinned","size":2048,"storedAt":1}],
	 "models":[],"jobs":[{"id":"j","mode":"pinned","what":"WBS06","state":"failed","error":"no such host","createdAt":1}]}`), "GET", "/admin/yow/firmware")
	res := fs.get("/admin/firmware")
	contains(t, res.body, "no such host", "failed", "2 KiB", "patched", "<dt>Came from</dt><dd>bridge</dd>") // an image an older release read from a bridge
}

func TestTheFirmwareDownloadTakesOnlyAHarmlessFileNameFromTheBackend(t *testing.T) {
	sha := strings.Repeat("a", 64)
	for name, disposition := range map[string]string{
		"a path":   `attachment; filename="../../etc/passwd"`,
		"markup":   `attachment; filename="<script>.bin"`,
		"nothing":  "",
		"no name":  "inline",
		"nonsense": ";;;",
	} {
		if got := downloadName(disposition, sha); got != "firmware_aaaaaaaa.bin" {
			t.Errorf("%s: %q", name, got)
		}
	}
	fs := newFaultStack(t)
	fs.fail(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Disposition", `inline; filename="x.html"`)
		w.Header().Set("Content-Length", "10")
		_, _ = w.Write([]byte("<b>")) // cut off
	}, "GET", "/admin/yow/firmware/"+sha)
	req, _ := http.NewRequest("GET", fs.web.URL+"/admin/firmware/"+sha, nil)
	resp, err := fs.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") != "application/octet-stream" || resp.Header.Get("Content-Disposition") != "attachment; filename=x.html" {
		t.Errorf("%v", resp.Header)
	}
}

func TestTheFirmwarePageSaysSoWhenTheServerHasNoYowSupport(t *testing.T) {
	contains(t, newFaultStack(t).get("/admin/firmware").body, "without support for scales")
}

func TestEveryFirmwareCallReportsABrokenBackend(t *testing.T) {
	fs := newScalesStack(t)
	sha := strings.Repeat("a", 64)
	fs.failAll(serverError, guards...)
	for _, res := range []result{
		fs.get("/admin/firmware"), fs.get("/admin/firmware/" + sha), fs.post("/admin/firmware/settings", v("days", "1")),
		fs.post("/admin/firmware/fetch", nil), fs.post("/admin/firmware/"+sha+"/delete", nil),
		fs.post("/admin/firmware/patch", nil), fs.post("/admin/firmware/"+sha+"/verify", nil),
		fs.post("/admin/firmware/client-cert", nil), fs.post("/admin/firmware/client-cert/WBS13/delete", nil),
	} {
		if res.code != http.StatusServiceUnavailable && res.code != http.StatusInternalServerError {
			t.Errorf("%d %s", res.code, res.body)
		}
	}
	fs.heal()
	fs.fail(answering(403, `{"code":"step_up_required","error":"enter a verification code first"}`), "GET", "/admin/yow/firmware/"+sha)
	if res := fs.get("/admin/firmware/" + sha); res.header.Get("Location") != "/admin/verify" {
		t.Errorf("%d %q", res.code, res.header.Get("Location"))
	}
}

// firmware.js narrows the version list to the chosen device. The harness runs it against a fake form
// (testdata/firmware_harness.js) where Node is installed.
func TestFirmwareScriptShowsTheVersionsOfTheChosenDevice(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	out, err := exec.Command(node, "testdata/firmware_harness.js", "static/firmware.js").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "all checks passed") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestKnownFirmwareIsChosenByDeviceAndVersion(t *testing.T) {
	fs := newScalesStack(t)
	contains(t, fs.get("/admin/firmware").body, `id="known"`, "Sleep Analyzer (WSM02)", `data-device="WSM02"`, "not verified", "Download all missing", "firmware.")
	var sent []string
	fs.fail(recording(&sent, 200, `{"message":"2 downloads were queued.","jobId":"j"}`), "POST", "/admin/yow/firmware/fetch")
	for _, c := range []struct {
		form url.Values
		body string
	}{
		{v("mode", "known", "model", "WBS06", "known_version", "551"), `{"mode":"known","model":"WBS06","version":551}`},
		{v("mode", "known-all"), `{"mode":"known-all"}`},
	} {
		sent = nil
		if res := fs.post("/admin/firmware/fetch", c.form); !flashed(res, "/admin/firmware", "2+downloads+were+queued.") {
			t.Fatalf("%q", res.header.Get("Location"))
		}
		if want := "/internal/v1/admin/yow/firmware/fetch " + c.body; len(sent) != 1 || sent[0] != want {
			t.Errorf("sent %q, want %q", sent, want)
		}
	}
	contains(t, fs.followed(fs.post("/admin/firmware/fetch", v("known_version", "x"))).body, "are whole numbers")
}

func TestTheFirmwarePatchAndCheckForms(t *testing.T) {
	fs := newScalesStack(t)
	sha := strings.Repeat("a", 64)
	var sent []string
	for _, p := range []string{"patch", sha + "/verify"} {
		fs.fail(recording(&sent, 200, `{"message":"Queued.","jobId":"j"}`), "POST", "/admin/yow/firmware/"+p)
	}
	for _, c := range []struct {
		path string
		form url.Values
		want string
	}{
		{"patch", v("mode", "one", "model", "WBS06", "recipe", "mine"), `patch {"mode":"one","model":"WBS06","recipe":"mine"}`},
		{"patch", v("mode", "all"), `patch {"mode":"all"}`},
		{sha + "/verify", nil, sha + "/verify"},
	} {
		sent = nil
		if res := fs.post("/admin/firmware/"+c.path, c.form); !flashed(res, "/admin/firmware", "Queued.") {
			t.Fatalf("%d %q", res.code, res.header.Get("Location"))
		}
		if want := "/internal/v1/admin/yow/firmware/" + c.want; len(sent) != 1 || strings.TrimSpace(sent[0]) != want {
			t.Errorf("sent %q, want %q", sent, want)
		}
	}
	if res := fs.post("/admin/firmware/nope/verify", nil); res.code != http.StatusNotFound {
		t.Errorf("%d", res.code)
	}
	for _, p := range []string{"patch", sha + "/verify"} {
		fs.fail(answering(403, `{"code":"step_up_required","error":"enter a verification code first"}`), "POST", "/admin/yow/firmware/"+p)
		if res := fs.post("/admin/firmware/"+p, nil); res.header.Get("Location") != "/admin/verify" {
			t.Errorf("%s: %d %q", p, res.code, res.header.Get("Location"))
		}
	}
}

func TestTheFirmwarePageShowsWhatCanBePatchedAndWhatWasChecked(t *testing.T) {
	fs := newScalesStack(t)
	body := fs.get("/admin/firmware").body
	contains(t, body, `id="recipes"`, "Firmware recipes", "Body Smart (WBS13)", "Default")
	for _, gone := range []string{`id="patch"`, "Build patched image", "Patch all"} {
		if strings.Contains(body, gone) {
			t.Errorf("an empty store shows %q", gone)
		}
	}
	image := func(origin, check string) string {
		return `{"sha256":"` + origin + `","model":"WBS06","kind":"patched","origin":"` + origin + `","verified":"none","size":1,"storedAt":1,"checkable":true` + check + `}`
	}
	check := func(rest string) string { return `,"check":{"jobId":"j","at":1,` + rest + `}` }
	images := []string{
		image("patch", check(`"state":"queued"`)),
		image("custom", check(`"state":"running"`)),
		image("c", check(`"state":"succeeded","version":7,"classification":"known_release","releaseStatus":"candidate"`)),
		image("d", check(`"state":"succeeded","classification":"known_stock"`)),
		image("e", check(`"state":"succeeded","classification":"custom"`)),
		image("f", check(`"state":"failed","error":"a bad checksum"`)),
		image("g", check(`"state":"expired"`)),
		image("h", ""),
	}
	fs.fail(answering(200, `{"days":0,"images":[`+strings.Join(images, ",")+`],
	 "models":[{"model":"WBS06","label":"One","stockStored":true,"releaseStatus":"candidate"},{"model":"WBS13","label":"Two","lookup":true,"requiresClientCert":true,"stockStored":true,"patchedStored":true,"releaseStatus":"released"}],
	 "recipes":[
	  {"model":"WBS06","modelLabel":"One","reference":"1181/yow127","label":"YOW release 127","stockVersion":1181,"version":127,"releaseStatus":"released","base":"stock","default":true,"stockStored":true},
	  {"model":"WBS13","modelLabel":"Two","reference":"1311/r1","label":"Quiet","description":"No beeps","stockVersion":1311,"version":103,"releaseStatus":"candidate","base":"yow103","stockStored":true},
	  {"model":"WBS13","modelLabel":"Two","reference":"1311/r2","label":"Loud","stockVersion":1311,"version":1311,"releaseStatus":"custom","base":"stock","stockStored":true,"stored":true}],
	 "jobs":[{"id":"1","mode":"inspect","what":"0123456789abcdef","state":"queued","createdAt":1},{"id":"2","mode":"patch","what":"WBS13 r1","state":"queued","createdAt":1},
	  {"id":"3","mode":"new-kind","what":"x","state":"queued","createdAt":1}]}`), "GET", "/admin/yow/firmware")
	body = html.UnescapeString(fs.get("/admin/firmware").body)
	contains(t, body, "patched by this server", "DexaFix recipe", "Check waiting (", "Check running (",
		"A known YOW release, version 7 (YOW: not yet tested on hardware) (", "Known stock firmware (", "Not a known stock image or YOW release (",
		"Check failed: a bad checksum (", "Check expired (", `action="/admin/firmware/h/verify"`, "Patch all", "Firmware recipes",
		"Stock 1181: stored", "Stock 1311: stored", ">One</strong>", ">Two</strong>", "Lookup: possible", "needs a client certificate",
		"Derived from yow103", "No beeps", "Default", `>YOW: not yet tested on hardware</span>`,
		`value="1181/yow127"`, `value="1311/r1"`, "image 01234567", "WBS13 r1", "new-kind")
	if strings.Contains(body, `value="1311/r2"`) {
		t.Error("a stored image is offered again")
	}
	if n := strings.Count(body, "Build patched image"); n != 2 { // yow127 and r1
		t.Errorf("%d patch buttons", n)
	}
	if strings.Contains(body, "DexaFix recipes") || strings.Contains(body, "Models with a recipe") {
		t.Error("the old tables are still shown")
	}
}

// The recipes are grouped by model and stock version, the model's lookup and certificate from the
// model list.
func TestRecipesAreGroupedByModelAndStockVersion(t *testing.T) {
	groups := groupRecipes([]apiclient.YOWFirmwareRecipe{
		{Model: "WBS13", Reference: "1311/a", StockVersion: 1311},
		{Model: "WBS13", ModelLabel: "Body Smart (WBS13)", Reference: "1311/b", StockVersion: 1311, StockStored: true},
		{Model: "WBS13", ModelLabel: "Body Smart (WBS13)", Reference: "1000/c", StockVersion: 1000},
		{Model: "WBS06", Reference: "1181/d", StockVersion: 1181},
	}, []apiclient.YOWFirmwareModel{{Model: "WBS13", Lookup: true, RequiresClientCert: true, ClientCertSet: true}})
	if len(groups) != 2 {
		t.Fatalf("%+v", groups)
	}
	a, b := groups[0], groups[1]
	if a.Model != "WBS13" || a.Label != "WBS13" || !a.Lookup || !a.RequiresClientCert || !a.ClientCertSet || len(a.Stocks) != 2 {
		t.Fatalf("%+v", a)
	}
	if a.Stocks[0].Version != 1311 || !a.Stocks[0].StockStored || len(a.Stocks[0].Recipes) != 2 || a.Stocks[1].Version != 1000 || a.Stocks[1].StockStored {
		t.Fatalf("%+v", a.Stocks)
	}
	if b.Model != "WBS06" || b.Label != "WBS06" || b.Lookup || b.RequiresClientCert || len(b.Stocks) != 1 || len(b.Stocks[0].Recipes) != 1 {
		t.Fatalf("%+v", b)
	}
}

func TestAnAdministratorUploadsAStockFirmwareFile(t *testing.T) {
	fs := newScalesStack(t)
	page := fs.get("/admin/firmware")
	contains(t, page.body, `id="upload"`, `action="/admin/firmware/upload"`, `enctype="multipart/form-data"`,
		`name="model"`, `<option value="WBS08">Body Scan (WBS08)</option>`, `name="version"`, `name="firmware"`, ">Upload<")

	// The frontend refuses what it can see before calling the backend.
	for _, c := range []struct {
		name   string
		fields map[string]string
		files  map[string][]byte
		want   string
	}{
		{"large field", map[string]string{"model": strings.Repeat("x", 1025), "version": "3201"}, map[string][]byte{"firmware": []byte("x")}, "The firmware upload could not be read."},
		{"no model", map[string]string{"version": "3201"}, map[string][]byte{"firmware": []byte("x")}, "Choose a scale."},
		{"no version", map[string]string{"model": "WBS08"}, map[string][]byte{"firmware": []byte("x")}, "Enter the stock firmware version as a positive whole number."},
		{"zero version", map[string]string{"model": "WBS08", "version": "0"}, map[string][]byte{"firmware": []byte("x")}, "Enter the stock firmware version as a positive whole number."},
		{"bad version", map[string]string{"model": "WBS08", "version": "x"}, map[string][]byte{"firmware": []byte("x")}, "Enter the stock firmware version as a positive whole number."},
		{"no file", map[string]string{"model": "WBS08", "version": "3201"}, nil, "Choose a firmware file."},
		{"too large", map[string]string{"model": "WBS08", "version": "3201"}, map[string][]byte{"firmware": make([]byte, apiclient.MaxFirmwareFile+1)}, "Choose a firmware file of at most 40 MiB."},
	} {
		t.Run(c.name, func(t *testing.T) {
			contains(t, fs.followed(fs.upload("/admin/firmware/upload", c.fields, c.files)).body, c.want)
		})
	}
	t.Run("not a multipart form", func(t *testing.T) {
		contains(t, fs.followed(fs.post("/admin/firmware/upload", v("model", "WBS08"))).body, "The firmware upload could not be read.")
	})
	for _, body := range []string{"--b\r\nbroken", "--b\r\nContent-Disposition: form-data; name=\"model\"\r\n\r\nWBS08"} {
		req, _ := http.NewRequest("POST", fs.web.URL+"/admin/firmware/upload", strings.NewReader(body))
		req.Header.Set("Content-Type", "multipart/form-data; boundary=b")
		contains(t, fs.followed(fs.do(req)).body, "The firmware upload could not be read.")
	}
	req, _ := http.NewRequest("POST", fs.web.URL+"/admin/firmware/upload", strings.NewReader("x"))
	req.Header.Set("Content-Type", "multipart/form-data")
	contains(t, fs.followed(fs.do(req)).body, "The firmware upload could not be read.")

	contains(t, fs.followed(fs.upload("/admin/firmware/upload", map[string]string{"model": "WBS08", "version": "3201"},
		map[string][]byte{"firmware": []byte("x")})).body, "Turn YOW scales on first.")
	fs.followed(fs.post("/admin/yow", v("yow_enabled", "1")))
	contains(t, fs.followed(fs.upload("/admin/firmware/upload", map[string]string{"model": "NOPE", "version": "1"},
		map[string][]byte{"firmware": []byte("x")})).body, "Choose a scale.")

	data := []byte("the Body Scan stock image from the administrator")
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	page = fs.followed(fs.upload("/admin/firmware/upload", map[string]string{"model": "WBS08", "version": "3201"},
		map[string][]byte{"firmware": data}))
	contains(t, page.body, "The firmware image was stored.", "Body Scan (WBS08)", "3201", "uploaded by an administrator",
		"Not verified", sha[:8], `href="/admin/firmware/`+sha+`"`)
	if strings.Contains(page.body, "Choose a scale.") {
		t.Error("the upload was refused")
	}
	f, err := yowstore.NewSQL(fs.store.DB(), fs.store.Sealer()).Firmware(context.Background(), sha)
	if err != nil || f.Model != "WBS08" || f.Version != 3201 || f.Kind != yowstore.FirmwareStock || f.Origin != yowstore.OriginUpload ||
		f.Verified != yowstore.VerifiedNone || string(f.Data) != string(data) || f.StoredBy != 1 {
		t.Fatalf("%+v %v", f, err)
	}
	if res := fs.get("/admin/firmware/" + sha); res.code != http.StatusOK || res.body != string(data) {
		t.Fatalf("%d %q", res.code, res.body)
	}
}

func TestTheFirmwareUploadSaysWhenTheBackendRefusesOrFails(t *testing.T) {
	fs := newScalesStack(t)
	fs.fail(answering(403, `{"code":"step_up_required","error":"enter a verification code first"}`), "POST", "/admin/yow/firmware/upload")
	res := fs.upload("/admin/firmware/upload", map[string]string{"model": "WBS08", "version": "3201"}, map[string][]byte{"firmware": []byte("x")})
	if res.header.Get("Location") != "/admin/verify" {
		t.Fatalf("%d %q", res.code, res.header.Get("Location"))
	}
	fs.heal()
	fs.failAll(serverError, guards...)
	res = fs.upload("/admin/firmware/upload", map[string]string{"model": "WBS08", "version": "3201"}, map[string][]byte{"firmware": []byte("x")})
	if res.code != http.StatusServiceUnavailable && res.code != http.StatusInternalServerError {
		t.Fatalf("%d %s", res.code, res.body)
	}
}
