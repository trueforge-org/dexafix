package frontend

import (
	"io"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// Admin -> Firmware: the store of YOW firmware images, its settings and the jobs workers do for it
// (downloads, patches and checks). The backend (yow_firmware_mount.go, yow_patch_mount.go) checks and does everything. A secret typed into the
// lookup form goes to the backend in the body of one request, and every answer is a redirect, so it
// is never shown again.

type firmwareView struct {
	Available    bool // false when this server has no YOW support
	Days         int
	Images       []firmwareImageRow
	Devices      []firmwareDevice // the devices of the known images, for the first dropdown
	Known        []apiclient.YOWFirmwareKnown
	Jobs         []firmwareJobRow
	RecipeGroups []firmwareRecipeGroup
	PatchAll     bool                 // a stock image of a recipe is stored
	Scales       []apiclient.YOWScale // the registered scales a lookup can be made as
	Sleep        []apiclient.YOWFirmwareSleep
}

type firmwareImageRow struct {
	apiclient.YOWFirmwareImage
	KiB       int64
	Short, At string
	From      string // the origin, as the page names it
	LastCheck string // empty before the first check
}

// firmwareRecipeGroup is a model's recipes: the lookup and client certificate of the model, and its
// recipes grouped by the stock image they start from.
type firmwareRecipeGroup struct {
	Model, Label                              string
	Lookup, RequiresClientCert, ClientCertSet bool
	Stocks                                    []firmwareStockGroup
}

type firmwareStockGroup struct {
	Version     int
	StockStored bool
	Recipes     []apiclient.YOWFirmwareRecipe
}

type firmwareDevice struct{ Name, Label string }

type firmwareJobRow struct {
	apiclient.YOWFirmwareJob
	At, How, Subject string
}

// firmwareOrigins and firmwareModes name the codes a person would not understand; others are shown
// as they are.
var (
	firmwareOrigins = map[string]string{"patch": "patched by this server", "custom": "DexaFix recipe"}
	firmwareModes   = map[string]string{
		"pinned": "Download (stock image)", "known": "Download (known firmware)", "url": "Download (address)",
		"lookup": "Ask Withings", "patch": "Patch", "inspect": "Check",
	}
	firmwareClasses = map[string]string{
		"known_release": "A known YOW release", "known_stock": "Known stock firmware",
		"custom": "Not a known stock image or YOW release",
	}
)

const firmwareCandidate = "candidate" // YOW's mark of a release that was not tried on hardware

func firmwareName(names map[string]string, code string) string {
	if name, ok := names[code]; ok {
		return name
	}
	return code
}

// firmwareCheckText says what the latest check of an image found, or where it is.
func firmwareCheckText(c *apiclient.YOWFirmwareCheck, u models.User) string {
	var text string
	switch c.State {
	case models.JobQueued:
		text = "Check waiting"
	case models.JobRunning:
		text = "Check running"
	case models.JobSucceeded:
		text = firmwareName(firmwareClasses, c.Classification)
		if c.Version != 0 {
			text += ", version " + strconv.FormatUint(uint64(c.Version), 10)
		}
		if c.ReleaseStatus == firmwareCandidate {
			text += " (YOW: not yet tested on hardware)"
		}
	default:
		text = "Check " + c.State
		if c.Error != "" {
			text += ": " + c.Error
		}
	}
	return text + " (" + whenIn(time.Unix(c.At, 0), u) + ")"
}

// firmwarePatcherCheckText is firmwareCheckText for an image of a model whose patch is another
// project's (OpenThings for the Sleep mat).
func firmwarePatcherCheckText(c *apiclient.YOWFirmwareCheck, patcher string, u models.User) string {
	if c.State != models.JobSucceeded {
		return firmwareCheckText(c, u)
	}
	os := firmwareClasses
	defer func() { firmwareClasses = os }()
	firmwareClasses = map[string]string{"known_release": "A known " + patcher + " build", "known_stock": "Known stock firmware", "custom": "Not a known stock image or " + patcher + " build"}
	return firmwareCheckText(c, u)
}

const adminFirmwarePath = "/admin/firmware"

func (s *Frontend) adminFirmwareRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/firmware", s.admin(s.adminFirmwarePage))
	mux.HandleFunc("POST /admin/firmware/settings", s.admin(s.adminFirmwareSettings))
	mux.HandleFunc("POST /admin/firmware/fetch", s.admin(s.adminFirmwareFetch))
	mux.HandleFunc("POST /admin/firmware/patch", s.admin(s.adminFirmwarePatch))
	mux.HandleFunc("POST /admin/firmware/{sha256}/verify", s.admin(s.adminFirmwareVerify))
	mux.HandleFunc("GET /admin/firmware/{sha256}", s.admin(s.adminFirmwareDownload))
	mux.HandleFunc("POST /admin/firmware/{sha256}/delete", s.admin(s.adminFirmwareDelete))
	mux.HandleFunc("POST /admin/firmware/client-cert", s.admin(s.adminFirmwareSetClientCert))
	mux.HandleFunc("POST /admin/firmware/client-cert/{model}/delete", s.admin(s.adminFirmwareClearClientCert))
}

func (s *Frontend) adminFirmwarePage(w http.ResponseWriter, r *http.Request, u models.User) {
	v := &firmwareView{Available: true}
	page, err := s.api.AdminYOWFirmware(r.Context())
	switch {
	case apiclient.IsCode(err, apiclient.CodeNotFound):
		v.Available = false
	case err != nil:
		s.fail(w, err)
		return
	default:
		if v.Scales, err = s.api.AdminYOWScales(r.Context()); err != nil {
			s.fail(w, err)
			return
		}
	}
	v.Days = page.Days
	v.Sleep = page.Sleep
	at := func(unix int64) string { return whenIn(time.Unix(unix, 0), u) }
	for _, x := range page.Images {
		row := firmwareImageRow{YOWFirmwareImage: x, KiB: (x.Size + 1023) / 1024, Short: shortHash(x.SHA256), At: at(x.StoredAt), From: firmwareName(firmwareOrigins, x.Origin)}
		if x.Check != nil {
			row.LastCheck = firmwareCheckText(x.Check, u)
			if x.Patcher != "" {
				row.LastCheck = firmwarePatcherCheckText(x.Check, x.Patcher, u)
			}
		}
		v.Images = append(v.Images, row)
	}
	v.RecipeGroups = groupRecipes(page.Recipes, page.Models)
	for _, g := range v.RecipeGroups {
		for _, st := range g.Stocks {
			v.PatchAll = v.PatchAll || st.StockStored
		}
	}
	v.Known = page.Known
	seen := map[string]bool{}
	for _, x := range page.Known {
		if !seen[x.Device] {
			v.Devices, seen[x.Device] = append(v.Devices, firmwareDevice{x.Device, x.Label}), true
		}
	}
	for _, x := range page.Jobs {
		subject := x.What
		if x.Mode == "inspect" {
			subject = "image " + shortHash(x.What)
		}
		v.Jobs = append(v.Jobs, firmwareJobRow{YOWFirmwareJob: x, At: at(x.CreatedAt), How: firmwareName(firmwareModes, x.Mode), Subject: subject})
	}
	s.render(w, "admin_firmware.html", http.StatusOK, pageData{Title: "Firmware · DexaFix", Tab: "admin", Section: "firmware", User: &u, Msg: flashParam(r), Timezone: u.Location().String(), Firmware: v})
}

func shortHash(sha string) string { return sha[:min(8, len(sha))] }

// groupRecipes puts the recipes under their model and the stock image they start from, keeping the
// backend's order.
func groupRecipes(all []apiclient.YOWFirmwareRecipe, models []apiclient.YOWFirmwareModel) []firmwareRecipeGroup {
	info := map[string]apiclient.YOWFirmwareModel{}
	for _, m := range models {
		info[m.Model] = m
	}
	var out []firmwareRecipeGroup
	byModel := map[string]int{}
	for _, x := range all {
		i, ok := byModel[x.Model]
		if !ok {
			m := info[x.Model]
			label := x.ModelLabel
			if label == "" {
				label = x.Model
			}
			out = append(out, firmwareRecipeGroup{Model: x.Model, Label: label, Lookup: m.Lookup,
				RequiresClientCert: m.RequiresClientCert, ClientCertSet: m.ClientCertSet})
			i = len(out) - 1
			byModel[x.Model] = i
		}
		g := &out[i]
		s := slices.IndexFunc(g.Stocks, func(st firmwareStockGroup) bool { return st.Version == x.StockVersion })
		if s < 0 {
			g.Stocks = append(g.Stocks, firmwareStockGroup{Version: x.StockVersion})
			s = len(g.Stocks) - 1
		}
		g.Stocks[s].StockStored = g.Stocks[s].StockStored || x.StockStored
		g.Stocks[s].Recipes = append(g.Stocks[s].Recipes, x)
	}
	return out
}

// formNumber reads a whole number of a form; an empty field is 0.
func formNumber(r *http.Request, name string) (int64, bool) {
	v := strings.TrimSpace(r.PostFormValue(name))
	if v == "" {
		return 0, true
	}
	n, err := strconv.ParseInt(v, 10, 32)
	return n, err == nil
}

func (s *Frontend) adminFirmwareSettings(w http.ResponseWriter, r *http.Request, _ models.User) {
	days, ok := formNumber(r, "days")
	if !ok || strings.TrimSpace(r.PostFormValue("days")) == "" {
		s.adminSaid(w, r, adminFirmwarePath, "The number of days is a whole number.", nil)
		return
	}
	res, err := s.api.AdminFirmwareSettings(r.Context(), apiclient.FirmwareSettingsForm{Days: int(days)})
	s.adminSaid(w, r, adminFirmwarePath, res.Message, err)
}

func (s *Frontend) adminFirmwareFetch(w http.ResponseWriter, r *http.Request, _ models.User) {
	scale, ok1 := formNumber(r, "scale")
	version, ok2 := formNumber(r, "version")
	maker, ok3 := formNumber(r, "manufacturer")
	known, ok4 := formNumber(r, "known_version")
	if !ok1 || !ok2 || !ok3 || !ok4 {
		s.adminSaid(w, r, adminFirmwarePath, "The firmware version and the manufacturer id are whole numbers.", nil)
		return
	}
	res, err := s.api.AdminYOWFirmwareFetch(r.Context(), apiclient.YOWFirmwareFetch{
		Mode: r.PostFormValue("mode"), Model: r.PostFormValue("model"), URL: r.PostFormValue("url"),
		ScaleID: scale, MAC: strings.TrimSpace(r.PostFormValue("mac")), Secret: strings.TrimSpace(r.PostFormValue("secret")),
		ModelCode: strings.TrimSpace(r.PostFormValue("model_code")), CurrentFirmware: int(version), ManufacturerID: int(maker),
		Version: int(known),
	})
	s.adminSaid(w, r, adminFirmwarePath, res.Message, err)
}

var (
	firmwareSHA = regexp.MustCompile(`^[0-9a-f]{64}$`)
	// firmwareFile is a name that is safe to save a download under.
	firmwareFile = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,127}$`)
)

// firmwareHash is the image of the path; anything that is no SHA-256 is not found.
func firmwareHash(w http.ResponseWriter, r *http.Request) (string, bool) {
	sha := r.PathValue("sha256")
	if !firmwareSHA.MatchString(sha) {
		http.NotFound(w, r)
		return "", false
	}
	return sha, true
}

// downloadName takes the file name the backend proposes, if it is a harmless one.
func downloadName(disposition, sha string) string {
	_, params, err := mime.ParseMediaType(disposition)
	if name := params["filename"]; err == nil && firmwareFile.MatchString(name) {
		return name
	}
	return "firmware_" + sha[:8] + ".bin"
}

// adminFirmwareDownload streams an image through. Only the file name is taken from the backend's
// headers, and it is always saved, never shown.
func (s *Frontend) adminFirmwareDownload(w http.ResponseWriter, r *http.Request, _ models.User) {
	sha, ok := firmwareHash(w, r)
	if !ok {
		return
	}
	resp, err := s.api.AdminYOWFirmwareDownload(r.Context(), sha)
	if apiclient.IsCode(err, apiclient.CodeStepUp) {
		http.Redirect(w, r, "/admin/verify", http.StatusSeeOther)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": downloadName(resp.Header.Get("Content-Disposition"), sha)}))
	if resp.ContentLength >= 0 {
		h.Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	if _, err := io.Copy(w, resp.Body); err != nil {
		log.Warn().Err(err).Msg("the firmware download was cut off")
	}
}

func (s *Frontend) adminFirmwareDelete(w http.ResponseWriter, r *http.Request, _ models.User) {
	sha, ok := firmwareHash(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminYOWFirmwareDelete(r.Context(), sha)
	s.adminSaid(w, r, adminFirmwarePath, res.Message, err)
}

func (s *Frontend) adminFirmwarePatch(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminYOWFirmwarePatch(r.Context(), apiclient.YOWFirmwarePatch{
		Mode: r.PostFormValue("mode"), Model: r.PostFormValue("model"), Recipe: r.PostFormValue("recipe"),
	})
	s.adminSaid(w, r, adminFirmwarePath, res.Message, err)
}

func (s *Frontend) adminFirmwareVerify(w http.ResponseWriter, r *http.Request, _ models.User) {
	sha, ok := firmwareHash(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminYOWFirmwareVerify(r.Context(), sha)
	s.adminSaid(w, r, adminFirmwarePath, res.Message, err)
}

// adminFirmwareSetClientCert saves the TLS client certificate and key a lookup needs for a model
// (apiclient.YOWFirmwareModel.RequiresClientCert). No real scale's client identity ships with
// DexaFix: an administrator must obtain and paste one themselves.
func (s *Frontend) adminFirmwareSetClientCert(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminYOWFirmwareSetClientCert(r.Context(), apiclient.YOWFirmwareClientCert{
		Model: r.PostFormValue("model"), CertPEM: r.PostFormValue("cert_pem"), KeyPEM: r.PostFormValue("key_pem"),
	})
	s.adminSaid(w, r, adminFirmwarePath, res.Message, err)
}

// adminFirmwareClearClientCert removes a model's stored client certificate.
func (s *Frontend) adminFirmwareClearClientCert(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminYOWFirmwareClearClientCert(r.Context(), r.PathValue("model"))
	s.adminSaid(w, r, adminFirmwarePath, res.Message, err)
}
