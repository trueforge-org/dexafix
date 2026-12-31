package frontend

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/overlay/content"
)

func overlayTestCA(t *testing.T, cn string) (der, pemData []byte) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err = x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	return der, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func overlayTestDigest(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func TestAnAdministratorKeepsTheOverlayContentLibrary(t *testing.T) {
	fs := newFaultStack(t)
	contains(t, fs.get("/admin/overlays").body, "Firmware overlays", `id="overlay-content"`, `id="overlay-plans"`,
		`action="/admin/overlays/content"`, `enctype="multipart/form-data"`, "Add content", "Private keys are not accepted")

	der, pemData := overlayTestCA(t, "Operator CA")
	// Uploaded as a file.
	page := fs.followed(fs.upload("/admin/overlays/content", nil, map[string][]byte{"content_file": pemData}))
	contains(t, page.body, "The overlay content was added.", "upload", "Not used")
	digest := overlayTestDigest(der)
	contains(t, page.body, `title="`+digest+`"`, digest[:8], `action="/admin/overlays/content/`+digest+`/delete"`)
	// Uploading the same certificate pasted, or as DER, is a duplicate.
	for _, res := range []result{
		fs.followed(fs.post("/admin/overlays/content", v("content_pem", string(pemData)))),
		fs.followed(fs.upload("/admin/overlays/content", nil, map[string][]byte{"content_file": der})),
	} {
		contains(t, res.body, "That overlay content is already in the library.")
	}

	// Files that are not one bounded certificate are refused, with the reason.
	for name, c := range map[string]struct {
		fields map[string]string
		files  map[string][]byte
		want   string
	}{
		"empty":       {nil, nil, "Choose a certificate file or paste a certificate."},
		"garbage":     {nil, map[string][]byte{"content_file": []byte("nonsense")}, "not a PEM or DER certificate"},
		"private key": {nil, map[string][]byte{"content_file": []byte("-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n")}, "Private keys are not accepted"},
		"too large":   {nil, map[string][]byte{"content_file": make([]byte, content.MaxBytes+1)}, "The certificate file is too large."},
	} {
		t.Run(name, func(t *testing.T) {
			contains(t, fs.followed(fs.upload("/admin/overlays/content", c.fields, c.files)).body, c.want)
		})
	}
	for _, body := range []string{"--b\r\nbroken", "--b\r\nContent-Disposition: form-data; name=\"content_file\"\r\n\r\nx"} {
		req, _ := http.NewRequest("POST", fs.web.URL+"/admin/overlays/content", strings.NewReader(body))
		req.Header.Set("Content-Type", "multipart/form-data; boundary=b")
		contains(t, fs.followed(fs.do(req)).body, "The certificate could not be read.")
	}
	req, _ := http.NewRequest("POST", fs.web.URL+"/admin/overlays/content", strings.NewReader("x"))
	req.Header.Set("Content-Type", "multipart/form-data")
	contains(t, fs.followed(fs.do(req)).body, "The certificate could not be read.")

	page = fs.followed(fs.post("/admin/overlays/content/"+digest+"/delete", nil))
	contains(t, page.body, "The overlay content was deleted.")
	if strings.Contains(page.body, digest[:8]) {
		t.Error("the deleted content is still listed")
	}
	if res := fs.post("/admin/overlays/content/nope/delete", nil); res.code != http.StatusNotFound {
		t.Errorf("bad digest: %d", res.code)
	}

	if res := fs.anonymous("GET", "/admin/overlays", nil); res.code != http.StatusSeeOther || res.header.Get("Location") != "/" {
		t.Errorf("anonymous: %d %q", res.code, res.header.Get("Location"))
	}
	fs.fail(serverError, "GET", "/admin/overlays")
	if res := fs.get("/admin/overlays"); res.code != http.StatusServiceUnavailable {
		t.Errorf("broken backend: %d", res.code)
	}
}

func TestTheOverlayPageRendersPlansOfSecretsInitAndToggles(t *testing.T) {
	fs := newFaultStack(t)
	a := strings.Repeat("a", 64)
	b := strings.Repeat("b", 64)
	c := strings.Repeat("c", 64)
	d := strings.Repeat("e", 64)
	old := strings.Repeat("d", 64)
	pageJSON := `{"contents":[
	 {"sha256":"` + a + `","mediaType":"application/x-x509-ca-cert","size":100,"source":"upload","uploadedAt":1,"user":"root","usedBy":["other"]},
	 {"sha256":"` + b + `","mediaType":"application/x-x509-ca-cert","size":200,"source":"init","deviceFolder":"wbs13","uploadedAt":1},
	 {"sha256":"` + c + `","mediaType":"application/x-x509-ca-cert","size":300,"source":"init","deviceFolder":"wup01","uploadedAt":1},
	 {"sha256":"` + d + `","mediaType":"application/x-x509-ca-cert","size":400,"source":"upload","uploadedAt":1}],
	 "plans":[
	  {"id":"plan1","version":1,"adapter":"x509-anchor-v1","recipe":{"model":"WBS13","stockVersion":1311,"id":"yow103","outputSha256":"` + strings.Repeat("1", 64) + `"},"compatible":["` + a + `","` + b + `"],"initContent":"` + b + `"},
	  {"id":"plan2","version":1,"adapter":"x509-anchor-v1","recipe":{"model":"WSM02","stockVersion":6201,"id":"ot105","outputSha256":"` + strings.Repeat("2", 64) + `"},"compatible":["` + c + `"],"initContent":"` + c + `",
	   "binding":{"planId":"plan2","planVersion":1,"adapter":"x509-anchor-v1","recipe":{"model":"WSM02","stockVersion":6201,"id":"ot105","outputSha256":"` + strings.Repeat("2", 64) + `"},"contentSha256":"` + c + `","createdAt":1,"user":"root","current":true}},
	  {"id":"plan3","version":1,"adapter":"x509-anchor-v1","recipe":{"model":"WBS08","stockVersion":3201,"id":"df1","outputSha256":"` + strings.Repeat("3", 64) + `"},"compatible":["` + a + `","` + b + `"]}],
	 "stale":[{"planId":"old-plan","planVersion":1,"adapter":"x509-anchor-v1","recipe":{"model":"WBS13","stockVersion":1311,"id":"old","outputSha256":"` + strings.Repeat("4", 64) + `"},"contentSha256":"` + old + `","createdAt":1}]}`
	fs.fail(answering(200, pageJSON), "GET", "/admin/overlays")
	body := fs.get("/admin/overlays").body
	contains(t, body,
		"secrets init (wbs13)", "secrets init (wup01)", "From secrets init", "In use", "root",
		`title="`+a+`"`, `title="`+b+`"`,
		"Secrets init content:", b[:8]+" (secrets init: wbs13)", "Off.",
		`action="/admin/overlays/plans/plan1/bind"`, `name="content" value="`+b+`"`, "Turn on",
		"On: bound to", `action="/admin/overlays/plans/plan2/delete"`, "Turn off",
		"Choose content", `<option value="`+a+`">`, `<span class="sr-only">Actions</span>`,
		"Recorded overlays outside the catalog", "old-plan", `action="/admin/overlays/plans/old-plan/delete"`)
	if strings.Contains(body, `<option value="`+b+`"`) {
		t.Error("secrets init content is offered for another plan to choose")
	}
	if strings.Contains(body, `action="/admin/overlays/content/`+b+`/delete"`) || strings.Contains(body, `action="/admin/overlays/content/`+c+`/delete"`) {
		t.Error("secrets init content offers a delete form")
	}
	if strings.Contains(body, "<script>") || strings.Contains(body, "onclick=") {
		t.Error("the page has an inline script or handler")
	}
	contains(t, body, `action="/admin/overlays/content/`+d+`/delete"`)

	// Turning a plan on posts its secrets init content; turning it off removes the binding.
	var sent []string
	fs.fail(recording(&sent, 200, `{"message":"The overlay was saved."}`), "POST", "/admin/overlays/plans/plan1/bind")
	if res := fs.post("/admin/overlays/plans/plan1/bind", v("content", b)); !flashed(res, "/admin/overlays", url.QueryEscape("The overlay was saved.")) {
		t.Fatalf("turn on: %d %q", res.code, res.header.Get("Location"))
	}
	if want := `/internal/v1/admin/overlays/plans/plan1/bind {"contentSha256":"` + b + `"}`; len(sent) != 1 || strings.TrimSpace(sent[0]) != want {
		t.Errorf("sent %q, want %q", sent, want)
	}
	sent = nil
	fs.fail(recording(&sent, 200, `{"message":"The overlay was removed."}`), "DELETE", "/admin/overlays/plans/plan2/bind")
	if res := fs.post("/admin/overlays/plans/plan2/delete", nil); !flashed(res, "/admin/overlays", url.QueryEscape("The overlay was removed.")) {
		t.Fatalf("turn off: %d %q", res.code, res.header.Get("Location"))
	}
	if want := "/internal/v1/admin/overlays/plans/plan2/bind"; len(sent) != 1 || strings.TrimSpace(sent[0]) != want {
		t.Errorf("sent %q, want %q", sent, want)
	}
	fs.heal()
	contains(t, fs.followed(fs.post("/admin/overlays/plans/plan1/bind", nil)).body, "Choose the content to bind.")
}

func TestTheOverlayPageHandlesAnEmptyCatalogCleanly(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, `{"contents":[],"plans":[],"stale":[]}`), "GET", "/admin/overlays")
	body := fs.get("/admin/overlays").body
	contains(t, body, "No overlay content is uploaded.", "No overlay plans are in this server's catalog.")
	if strings.Contains(body, "Recorded overlays outside the catalog") {
		t.Error("an empty page shows stale overlays")
	}
}
