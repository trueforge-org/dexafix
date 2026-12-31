package mainbackend

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/store"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
)

// The firmware store in the api (design sections 24.7 to 24.9): the backend half of the yow-firmware
// worker, the store behind the bridge's set-up flow, and the administrator's routes. The server
// makes no outgoing connection and parses no image: a worker downloads stock images from Withings,
// and patched ones are built by the yow-patch worker (yow_patch_mount.go). Whatever brings the bytes,
// their size and hash are checked here again.

const (
	firmwarePath = apiclient.Prefix + "/admin/yow/firmware"

	auditYowFirmwareStore      = "yow.firmware.store"
	auditYowFirmwareSend       = "yow.firmware.send"
	auditYowFirmwareFetch      = "yow.firmware.fetch"
	auditYowFirmwareDownload   = "yow.firmware.download"
	auditYowFirmwareDelete     = "yow.firmware.delete"
	auditYowFirmwareClientCert = "yow.firmware.client_cert"

	firmwareKeyPrefix  = bridgeapi.KindFirmware + ":"
	firmwareRunning    = 1
	firmwareAttempts   = 3
	firmwareRetryBase  = time.Minute
	firmwareJobTimeout = 10 * time.Minute // a slow download of a few MiB, tried over HTTPS and HTTP
	// firmwareAsked is how long an administrator's fetch waits for a worker, firmwareWanted a
	// download the server asked for by itself.
	firmwareAsked  = 10 * time.Minute
	firmwareWanted = time.Hour
	// maxStockDownloadsPerDay is how often a day a set-up may make the server download the stock
	// image of one model.
	maxStockDownloadsPerDay = 4
	// firmwareJobsShown are the latest downloads of the page.
	firmwareJobsShown = 20
)

func init() {
	auditLabels[auditYowFirmwareStore] = "YOW firmware stored"
	auditLabels[auditYowFirmwareSend] = "YOW firmware sent to a bridge"
	auditLabels[auditYowFirmwareFetch] = "YOW firmware download asked"
	auditLabels[auditYowFirmwareDownload] = "YOW firmware downloaded"
	auditLabels[auditYowFirmwareDelete] = "YOW firmware deleted"
	auditLabels[auditYowFirmwareClientCert] = "YOW firmware lookup settings changed"
}

// yowFirmwarePins are the pinned images; tests pin images of their own.
var yowFirmwarePins = yowprofile.Firmwares

// yowFirmwareCatalogue is the list of known images; tests list images of their own.
var yowFirmwareCatalogue = devicemodel.KnownFirmware

// The modes of a fetch of known images: one, or all that are not stored.
const fetchAllKnown = "known-all"

// knownImage finds a known image by device and version.
func knownImage(device string, version int) (devicemodel.FirmwareImage, bool) {
	for _, f := range yowFirmwareCatalogue() {
		if f.Device == device && f.Version == version {
			return f, true
		}
	}
	return devicemodel.FirmwareImage{}, false
}

// knownStored tells whether a known image is in the store. One without a hash is told by where it came
// from.
func knownStored(k devicemodel.FirmwareImage, all []yowstore.Firmware) bool {
	for _, f := range all {
		if k.SHA256 != "" && f.SHA256 == k.SHA256 {
			return true
		}
		if k.SHA256 == "" && f.Origin == yowstore.OriginCatalogue && f.Model == k.Device && f.Version == k.Version {
			return true
		}
	}
	return false
}

// firmwarePin finds the pins of a model by our name or YOW's key.
func firmwarePin(model string) (yowprofile.Firmware, bool) {
	p, ok := yowprofile.Lookup(model)
	if ok {
		for _, f := range yowFirmwarePins() {
			if f.Model == p.Name {
				return f, true
			}
		}
	}
	return yowprofile.Firmware{}, false
}

// firmwarePinned finds the image of a hash: a pinned stock or patched image, or the output of any
// recipe DexaFix ships.
func firmwarePinned(sha string) (yowprofile.Firmware, yowprofile.Image, string, bool) {
	for _, f := range yowFirmwarePins() {
		if f.Stock.SHA256 == sha {
			return f, f.Stock, yowstore.FirmwareStock, true
		}
		if f.Patched.SHA256 == sha {
			return f, f.Patched, yowstore.FirmwarePatched, true
		}
	}
	if e, ok := yowRecipes().ByOutput(sha); ok {
		if _, sleep := sleepPin(e.Model); sleep { // a sleep mat's images are not the scale path's pins
			return yowprofile.Firmware{}, yowprofile.Image{}, "", false
		}
		return yowprofile.Firmware{Model: e.Model},
			yowprofile.Image{Version: int(e.Version), Size: e.Size, SHA256: e.SHA256}, yowstore.FirmwarePatched, true
	}
	return yowprofile.Firmware{}, yowprofile.Image{}, "", false
}

func yowFirmwareProvider() workerProvider {
	return workerProvider{
		Name: bridgeapi.ProviderFirmware, Label: "YOW firmware download",
		Kinds: []kindSpec{{
			Kind: bridgeapi.KindFirmware, Label: "YOW firmware download",
			Defaults: kindDefaults{MaxRunning: firmwareRunning, MaxAttempts: firmwareAttempts, RetryBase: firmwareRetryBase, Timeout: firmwareJobTimeout},
			Lease:    leaseYowFirmware,
			Apply:    applyYowFirmware,
		}},
	}
}

// firmwareJob is the payload of a queued download, sealed with the job and cleared when it ends.
type firmwareJob struct {
	Mode    string `json:"mode"`
	Model   string `json:"model,omitempty"`
	Version int    `json:"version,omitempty"` // of a known image
	URL     string `json:"url,omitempty"`
	By      int64  `json:"by,omitempty"` // the administrator who asked
	// A lookup is made as the registered scale ScaleID, whose secret is read at the lease, or as the
	// typed Identity. CurrentFirmware, when set, is reported instead of the registered scale's.
	ScaleID         int64                       `json:"scale_id,omitempty"`
	CurrentFirmware int                         `json:"current_firmware,omitempty"`
	ManufacturerID  int                         `json:"manufacturer_id,omitempty"`
	Identity        *bridgeapi.FirmwareIdentity `json:"identity,omitempty"`
}

func firmwareJobOf(j models.Job) (firmwareJob, error) {
	var p firmwareJob
	err := json.Unmarshal([]byte(j.Payload), &p)
	return p, err
}

// clientIdentity is the administrator-supplied lookup settings of one model, kept under
// settingFirmwareClientCerts, encrypted like every setting: the TLS client certificate and private
// key (PEM) Withings asks a model for (yowprofile.Profile.RequiresClientCert), and the MAC address
// and secret of a real scale of that model. Either part may be empty; the MAC and secret go
// together. They are presented to Withings only for the firmware lookup of that model. No real
// scale's client identity ships with the server: it is not in any public firmware image.
type clientIdentity struct {
	Model   string `json:"model"`
	CertPEM string `json:"cert_pem,omitempty"`
	KeyPEM  string `json:"key_pem,omitempty"`
	MAC     string `json:"mac,omitempty"`
	Secret  string `json:"secret,omitempty"`
}

// decodeFirmwareClientCerts parses the stored setting, keyed by model name. An empty value is no
// identities, not an error.
func decodeFirmwareClientCerts(v string) (map[string]clientIdentity, error) {
	out := map[string]clientIdentity{}
	if v == "" {
		return out, nil
	}
	var list []clientIdentity
	if err := json.Unmarshal([]byte(v), &list); err != nil {
		return nil, err
	}
	for _, c := range list {
		out[c.Model] = c
	}
	return out, nil
}

// encodeFirmwareClientCerts makes the stored setting value of a set of identities.
func encodeFirmwareClientCerts(certs map[string]clientIdentity) string {
	list := make([]clientIdentity, 0, len(certs))
	for _, c := range certs {
		list = append(list, c)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Model < list[j].Model })
	return string(must.Value(json.Marshal(list)))
}

// firmwareCertRefusal says why a lookup of model cannot be queued: Withings asks this model for a
// client certificate (yowprofile.Profile.RequiresClientCert) that is not configured. Empty means the
// lookup may proceed.
func (s *Backend) firmwareCertRefusal(model string) string {
	p, ok := yowprofile.Lookup(model)
	if !ok || !p.RequiresClientCert {
		return ""
	}
	if id, ok := s.cfg().yow.firmwareClientCerts[p.Name]; ok && id.CertPEM != "" && id.KeyPEM != "" {
		return ""
	}
	return "Withings asks this model for a certificate that only the scale has. Add the scale's client certificate on the firmware page, or give the firmware address instead."
}

func leaseYowFirmware(ctx context.Context, s *Backend, j models.Job) (any, error) {
	p, err := firmwareJobOf(j)
	if err != nil || s.yow == nil {
		return nil, permanent(errors.New("unreadable job"))
	}
	out := bridgeapi.FirmwarePayload{Mode: p.Mode, Model: p.Model, URL: p.URL}
	if p.Mode == bridgeapi.FirmwareKnown {
		k, ok := knownImage(p.Model, p.Version)
		if !ok {
			return nil, permanent(errors.New("this image is no longer in the list of known ones"))
		}
		out.Version, out.URL, out.Size, out.SHA256 = k.Version, k.URL, k.Size, k.SHA256
		return out, nil
	}
	if p.Mode != bridgeapi.FirmwareLookup {
		return out, nil
	}
	id := p.Identity
	if p.ScaleID != 0 {
		sc, err := s.yow.stores.ScaleByDevice(ctx, p.ScaleID)
		if errors.Is(err, yowstore.ErrNotFound) {
			return nil, permanent(errors.New("the scale no longer exists"))
		}
		if err != nil {
			return nil, err
		}
		id = scaleIdentity(sc, p)
	}
	if id == nil || id.Valid() != nil {
		return nil, permanent(errors.New("this scale cannot be looked up; give the firmware address instead"))
	}
	out.Identity = id
	if cert, ok := s.cfg().yow.firmwareClientCerts[p.Model]; ok {
		out.ClientCertPEM, out.ClientKeyPEM = cert.CertPEM, cert.KeyPEM
	}
	return out, nil
}

// scaleIdentity is a registered scale as Withings knows it.
func scaleIdentity(sc yowstore.Scale, p firmwareJob) *bridgeapi.FirmwareIdentity {
	profile, _ := yowprofile.Lookup(sc.Model) // enrolment only stores a known model
	current := p.CurrentFirmware
	if current == 0 {
		current = sc.FirmwareVersion
	}
	return &bridgeapi.FirmwareIdentity{MAC: sc.MAC, Secret: sc.Secret, ModelCode: profile.YOWKey,
		CurrentFirmware: current, ManufacturerID: p.ManufacturerID}
}

var (
	firmwareHashRE   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	firmwareSecretRE = regexp.MustCompile(`^[0-9a-fA-F]{16}$`)
)

// applyYowFirmware checks what a worker downloaded and stores it. The job keeps the hash and the size.
func applyYowFirmware(ctx context.Context, s *Backend, j models.Job, result json.RawMessage) (string, error) {
	var got bridgeapi.FirmwareResult
	p, err := firmwareJobOf(j)
	if err != nil || s.yow == nil || json.Unmarshal(result, &got) != nil {
		return "", errBadResult
	}
	if !got.Offered {
		if p.Mode != bridgeapi.FirmwareLookup {
			return "", errBadResult
		}
		return "", refusedResult("Withings offered no firmware for this scale; try another reported version")
	}
	f, err := checkFirmwareResult(p, got)
	if err != nil {
		return "", err
	}
	f.StoredAt, f.StoredBy = time.Now(), p.By
	switch err := s.yow.stores.PutFirmware(ctx, f); {
	case errors.Is(err, yowstore.ErrFirmwareFull):
		return "", refusedResult("the firmware store is full; delete an image first")
	case errors.Is(err, yowstore.ErrBadFirmware), errors.Is(err, yowstore.ErrFirmwareHash):
		return "", errBadResult
	case err != nil:
		return "", err
	}
	s.auditBackground(0, auditYowFirmwareStore, firmwareDetail(f))
	s.patchOnArrival(ctx, f.SHA256)
	out, _ := json.Marshal(map[string]any{"sha256": f.SHA256, "size": len(f.Data)}) // a string and a number
	return string(out), nil
}

// checkFirmwareResult makes the row of a downloaded image: the size and the hash are computed here,
// and a pinned download must be the pinned image.
func checkFirmwareResult(p firmwareJob, got bridgeapi.FirmwareResult) (yowstore.Firmware, error) {
	var none yowstore.Firmware
	sum := sha256.Sum256(got.Image)
	sha := hex.EncodeToString(sum[:])
	if len(got.Image) == 0 || len(got.Image) > bridgeapi.MaxFirmwareBytes || len(got.Image) != got.Size || sha != got.SHA256 {
		return none, errBadResult
	}
	source, err := bridgeapi.ParseFirmwareURL(got.SourceURL, "https", "http")
	if err != nil {
		return none, errBadResult
	}
	f := yowstore.Firmware{SHA256: sha, Model: p.Model, Kind: yowstore.FirmwareStock, SourceURL: source.String(), Data: got.Image}
	switch p.Mode {
	case bridgeapi.FirmwarePinned:
		_, stock, ok := stockOf(p.Model)
		if !ok || sha != stock.SHA256 || len(got.Image) != stock.Size {
			return none, errBadResult
		}
		f.Origin = yowstore.OriginRecipe
	case bridgeapi.FirmwareLookup:
		f.Origin, f.Verified = yowstore.OriginLookup, yowstore.VerifiedSHA1
	case bridgeapi.FirmwareURL:
		f.Origin, f.Verified = yowstore.OriginURL, yowstore.VerifiedNone
	case bridgeapi.FirmwareKnown:
		k, ok := knownImage(p.Model, p.Version)
		if !ok || (k.SHA256 != "" && (sha != k.SHA256 || len(got.Image) != k.Size)) {
			return none, errBadResult
		}
		f.Origin, f.Version, f.Verified = yowstore.OriginCatalogue, k.Version, yowstore.VerifiedNone
		if k.SHA256 != "" {
			f.Verified = yowstore.VerifiedPinned
		}
	default:
		return none, errBadResult
	}
	if model, image, kind, ok := storedPin(sha); ok { // whatever the way, a known image
		f.Model, f.Version, f.Kind, f.Verified = model, image.Version, kind, yowstore.VerifiedPinned
	}
	return f, nil
}

func firmwareDetail(f yowstore.Firmware) string {
	return "sha256=" + f.SHA256 + " model=" + strconv.Quote(f.Model) + " version=" + strconv.Itoa(f.Version) + " kind=" + f.Kind
}

// ---- the set-up flow ----

// yowFirmware is the firmware store as the bridge's broker uses it.
type yowFirmware struct{ s *Backend }

// imageOf is the patched image a recipe gives.
func imageOf(e recipe.Entry) yowprofile.Image {
	return yowprofile.Image{Version: int(e.Version), Size: e.Size, SHA256: e.SHA256}
}

// stockJob is the download of a recipe's stock image: the default's is fetched as pinned, any other
// through the list of known images.
func stockJob(e recipe.Entry) firmwareJob {
	if e.Default {
		return firmwareJob{Mode: bridgeapi.FirmwarePinned, Model: e.Model}
	}
	return firmwareJob{Mode: bridgeapi.FirmwareKnown, Model: e.Model, Version: int(e.StockVersion)}
}

// Want asks for what is missing of the patched image of a recipe (empty reference: the model's
// default): the stock image when that is missing and there is room, and the patched one. It reads no
// image and waits for neither. An unknown model or reference gives ErrNoFirmware before anything is
// queued.
func (y yowFirmware) Want(ctx context.Context, a bridgebackend.Actor, model, ref string) (bridgebackend.FirmwarePlan, error) {
	s := y.s
	var none bridgebackend.FirmwarePlan
	e, err := yowRecipes().Get(model, ref)
	if err != nil {
		return none, bridgebackend.ErrNoFirmware
	}
	all, err := s.yow.stores.ListFirmware(ctx)
	if err != nil {
		log.Error().Err(err).Msg("could not read the firmware store")
		return none, errors.New("the firmware store could not be read")
	}
	plan := bridgebackend.FirmwarePlan{Pin: imageOf(e)}
	stock, total := false, int64(0)
	for _, f := range all {
		stock = stock || f.SHA256 == e.SourceSHA256
		plan.Stored = plan.Stored || f.SHA256 == e.SHA256
		total += f.Size
	}
	if !stock && len(all) < yowstore.MaxFirmwareImages && total+int64(e.SourceSize) <= yowstore.MaxFirmwareTotal {
		s.wantStockFirmware(ctx, a, e)
	}
	if !plan.Stored {
		s.wantPatched(ctx, a, e, all)
	}
	return plan, nil
}

// State tells whether the patched image of a recipe is stored, and whether a worker still makes it.
func (y yowFirmware) State(ctx context.Context, model, ref string) (bridgebackend.FirmwareState, error) {
	s := y.s
	var st bridgebackend.FirmwareState
	e, _ := yowRecipes().Get(model, ref) // Want found it
	// The jobs are read first: one that ends has stored its image before, and the download of the
	// stock image has queued the patch before.
	jobs, err := s.store.ListJobs(ctx, models.JobFilter{Kinds: []string{bridgeapi.KindFirmware, bridgeapi.KindPatch},
		States: []string{models.JobQueued, models.JobRunning}, Limit: 1000})
	if err != nil {
		return st, err
	}
	all, err := s.yow.stores.ListFirmware(ctx)
	if err != nil {
		return st, err
	}
	stock := firmwareKey(stockJob(e))
	patched := patchKey(patchJob{Mode: bridgeapi.PatchBuild, Model: model, Recipe: jobRef(e)})
	for _, j := range jobs {
		st.Working = st.Working || j.DedupeKey == stock || j.DedupeKey == patched
	}
	for _, f := range all {
		st.Stock = st.Stock || f.SHA256 == e.SourceSHA256
		st.Stored = st.Stored || f.SHA256 == e.SHA256
	}
	return st, nil
}

// wantStockFirmware queues the download of a recipe's stock image. Anybody who may flash causes it,
// and it makes a worker call Withings, so it is counted in the database: per model and recipe,
// whoever asked, at most once an hour and a few times a day, however the earlier downloads ended.
func (s *Backend) wantStockFirmware(ctx context.Context, a bridgebackend.Actor, e recipe.Entry) {
	job := stockJob(e)
	detail := "mode=" + job.Mode + " model=" + strconv.Quote(e.Model) + recipeDetail(e) + " for a set-up"
	now := time.Now()
	id, ok, err := s.reserve(ctx, yowEnroller{UserID: a.UserID, IP: a.IP}, auditYowFirmwareFetch, detail, store.AuditCap{
		Since: now.Add(-time.Hour), Max: 1, AnyActor: true, SameDetail: true,
		Also: []store.AuditCap{{Since: now.Add(-24 * time.Hour), Max: maxStockDownloadsPerDay, AnyActor: true, SameDetail: true}}})
	if err != nil {
		log.Error().Err(err).Msg("could not count the firmware downloads")
		return
	}
	if !ok {
		return
	}
	_, created, err := s.enqueueJob(ctx, enqueueSpec{Kind: bridgeapi.KindFirmware, Origin: models.JobOriginSystem,
		Dedupe: firmwareKey(job), Payload: job, Expires: firmwareWanted})
	if err != nil {
		log.Warn().Err(err).Str("model", e.Model).Str("recipe", e.Ref).Msg("could not ask for the stock firmware")
	}
	if !created {
		s.unreserve(ctx, id) // nothing new will call Withings
	}
}

// Load reads the stored patched image of a recipe. A damaged one goes, so that the next build
// replaces it.
func (y yowFirmware) Load(ctx context.Context, model, ref string) ([]byte, error) {
	s := y.s
	e, _ := yowRecipes().Get(model, ref) // Want found it
	full, err := s.yow.stores.Firmware(ctx, e.SHA256)
	if errors.Is(err, yowstore.ErrFirmwareHash) {
		if derr := s.yow.stores.DeleteFirmware(ctx, e.SHA256); derr != nil {
			log.Warn().Err(derr).Msg("could not remove a damaged firmware image")
		}
	}
	if err != nil {
		return nil, fmt.Errorf("read the stored firmware image: %w", err)
	}
	if len(full.Data) != e.Size {
		return nil, errors.New("the stored firmware image has another size than the recipe's")
	}
	return full.Data, nil
}

// Sent records a stored image of a recipe that went to a bridge.
func (y yowFirmware) Sent(ctx context.Context, a bridgebackend.Actor, model, ref string, pin yowprofile.Image) {
	e, err := yowRecipes().Get(model, ref) // Want found it
	detail := firmwareDetail(yowstore.Firmware{SHA256: pin.SHA256, Model: e.Model, Version: pin.Version, Kind: yowstore.FirmwarePatched})
	if err == nil && !e.Default {
		detail += " recipe=" + e.Ref
	}
	y.s.yowActorAudit(ctx, a, auditYowFirmwareSend, detail)
}

// purgeFirmware removes the images that are older than the retention setting; 0 keeps them.
func (s *Backend) purgeFirmware(ctx context.Context) {
	if s.yow == nil {
		return
	}
	days := s.cfg().yow.firmwareDays
	if days <= 0 {
		return
	}
	n, err := s.yow.stores.PurgeFirmware(ctx, time.Now().AddDate(0, 0, -days))
	switch {
	case err != nil && ctx.Err() == nil:
		log.Error().Err(err).Msg("purge old firmware")
	case n > 0:
		log.Info().Int64("deleted", n).Msg("purged old firmware images")
	}
}

// ---- the administrator's routes ----

func (s *Backend) yowFirmwareRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+firmwarePath, s.internalAdmin(s.yowFirmwareList))
	mux.HandleFunc("GET "+firmwarePath+"/{sha256}", s.internalAdmin(s.yowFirmwareDownload))
	mux.HandleFunc("POST "+firmwarePath+"/fetch", s.internalAdmin(s.yowFirmwareFetch))
	mux.HandleFunc("POST "+firmwarePath+"/upload", s.internalAdmin(s.yowFirmwareUpload))
	mux.HandleFunc("DELETE "+firmwarePath+"/{sha256}", s.internalAdmin(s.yowFirmwareDelete))
	mux.HandleFunc("POST "+firmwarePath+"/client-cert", s.internalAdmin(s.yowFirmwareSetClientCert))
	mux.HandleFunc("DELETE "+firmwarePath+"/client-cert/{model}", s.internalAdmin(s.yowFirmwareClearClientCert))
}

func (s *Backend) yowFirmwareList(w http.ResponseWriter, r *http.Request, _ models.User) {
	ctx := r.Context()
	all, err := s.yow.stores.ListFirmware(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	names, err := s.userNames(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	jobs, err := s.store.ListJobs(ctx, models.JobFilter{Kinds: []string{bridgeapi.KindFirmware, bridgeapi.KindPatch}, Limit: firmwareJobsShown})
	if err != nil {
		internalError(w, err)
		return
	}
	checks, err := s.firmwareChecks(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	set := yowRecipes()
	y := s.cfg().yow
	out := apiclient.AdminYOWFirmware{Days: y.firmwareDays, Images: []apiclient.YOWFirmwareImage{},
		Models: []apiclient.YOWFirmwareModel{}, Known: []apiclient.YOWFirmwareKnown{}, Jobs: []apiclient.YOWFirmwareJob{}}
	stored := map[string]bool{}
	for _, f := range all {
		stored[f.SHA256] = true
		x := apiclient.YOWFirmwareImage{SHA256: f.SHA256, Model: f.Model, Version: f.Version, Kind: f.Kind, Origin: f.Origin,
			Verified: f.Verified, Size: f.Size, SourceURL: f.SourceURL, StoredAt: f.StoredAt.Unix(), StoredBy: f.StoredBy}
		x.Checkable, x.Check = len(set.List(f.Model)) > 0, checks[f.SHA256]
		if _, ok := sleepPin(f.Model); ok {
			x.Patcher = sleepPatcher
		}
		if u, ok := names[f.StoredBy]; ok {
			x.User = userDisplayName(u)
		}
		out.Images = append(out.Images, x)
	}
	listed := map[string]bool{}
	for _, f := range yowFirmwarePins() {
		p, _ := yowprofile.Lookup(f.Model) // a test holds the pins to the profiles
		listed[p.Name] = true
		id := y.firmwareClientCerts[p.Name]
		status := ""
		if r, err := set.Default(f.Model); err == nil {
			status = r.ReleaseStatus
		}
		out.Models = append(out.Models, firmwareModel(p, id, status, f.Stock.Version, f.Patched.Version,
			stored[f.Stock.SHA256], stored[f.Patched.SHA256]))
	}
	// A model with a recipe but no pin (the WBS08) still needs its lookup settings and is listed
	// where it has recipes, so an administrator can save them and upload its stock image.
	for _, p := range yowprofile.Profiles() {
		if listed[p.Name] || len(set.List(p.Name)) == 0 {
			continue
		}
		out.Models = append(out.Models, firmwareModel(p, y.firmwareClientCerts[p.Name], "", 0, 0, false, false))
	}
	out.Recipes = allRecipes(set, stored)
	out.Sleep = sleepModels(set, stored)
	for _, k := range yowFirmwareCatalogue() {
		out.Known = append(out.Known, apiclient.YOWFirmwareKnown{Device: k.Device, Label: k.Label, Version: k.Version,
			Verified: k.SHA256 != "", Stored: knownStored(k, all)})
	}
	for _, j := range jobs {
		_, rest, _ := strings.Cut(j.DedupeKey, ":") // the kind, then the mode and what
		mode, what, _ := strings.Cut(rest, ":")
		out.Jobs = append(out.Jobs, apiclient.YOWFirmwareJob{ID: j.PublicID, Mode: mode, What: what, State: j.State,
			Error: j.Error, CreatedAt: j.CreatedAt.Unix()})
	}
	internalJSON(w, http.StatusOK, out)
}

// firmwareModel makes the model row the firmware page and the lookup use.
func firmwareModel(p yowprofile.Profile, id clientIdentity, status string, stockVersion, patchedVersion int, stockStored, patchedStored bool) apiclient.YOWFirmwareModel {
	lookup := bridgeapi.FirmwareIdentity{MAC: "000000000000", Secret: "0000000000000000", ModelCode: p.YOWKey}.Valid() == nil
	return apiclient.YOWFirmwareModel{ReleaseStatus: status, Model: p.Name, Label: p.Label, Code: p.YOWKey, Lookup: lookup,
		StockVersion: stockVersion, PatchedVersion: patchedVersion, StockStored: stockStored, PatchedStored: patchedStored,
		RequiresClientCert: p.RequiresClientCert, ClientCertSet: id.CertPEM != "" && id.KeyPEM != "",
		DeviceSet: id.MAC != "", MAC: id.MAC}
}

// yowFirmwareUpload stores a firmware file an administrator uploads by hand for a model and a
// stock version. The bytes are checked only for size and their own SHA-256: the page marks them not
// verified. It is the way to give a model whose stock image cannot be downloaded (the WBS08) its
// base image.
func (s *Backend) yowFirmwareUpload(w http.ResponseWriter, r *http.Request, u models.User) {
	if s.yowOff(w) {
		return
	}
	q := r.URL.Query()
	p, ok := yowprofile.Lookup(strings.TrimSpace(q.Get("model")))
	if !ok {
		adminMsg(w, "Choose a scale.")
		return
	}
	v, err := strconv.ParseUint(strings.TrimSpace(q.Get("version")), 10, 32)
	if err != nil || v == 0 {
		adminMsg(w, "Enter the stock firmware version as a positive whole number.")
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, bridgeapi.MaxFirmwareBytes+1))
	if err != nil {
		adminMsg(w, "The firmware file could not be read.")
		return
	}
	if len(data) == 0 {
		adminMsg(w, "Choose a firmware file.")
		return
	}
	if len(data) > bridgeapi.MaxFirmwareBytes {
		adminMsg(w, "The firmware file is too large: an image is at most 40 MiB.")
		return
	}
	sum := sha256.Sum256(data)
	f := yowstore.Firmware{SHA256: hex.EncodeToString(sum[:]), Model: p.Name, Version: int(v), Kind: yowstore.FirmwareStock,
		Origin: yowstore.OriginUpload, Verified: yowstore.VerifiedNone, StoredAt: time.Now(), StoredBy: u.ID, Data: data}
	err = s.yow.stores.PutFirmware(r.Context(), f)
	if errors.Is(err, yowstore.ErrFirmwareFull) {
		adminMsg(w, "The firmware store is full; delete an image first.")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditYowFirmwareStore, firmwareDetail(f))
	s.patchOnArrival(r.Context(), f.SHA256)
	adminMsg(w, "The firmware image was stored.")
}

// firmwarePathImage loads the image the path names.
func (s *Backend) firmwarePathImage(w http.ResponseWriter, r *http.Request) (yowstore.Firmware, bool) {
	sha := r.PathValue("sha256")
	err := yowstore.ErrNotFound
	var f yowstore.Firmware
	if firmwareHashRE.MatchString(sha) {
		f, err = s.yow.stores.Firmware(r.Context(), sha)
	}
	if err != nil {
		internalError(w, yowNotFound(err))
		return f, false
	}
	return f, true
}

func (s *Backend) yowFirmwareDownload(w http.ResponseWriter, r *http.Request, _ models.User) {
	f, ok := s.firmwarePathImage(w, r)
	if !ok {
		return
	}
	s.audit(r, 0, auditYowFirmwareDownload, firmwareDetail(f))
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Length", strconv.Itoa(len(f.Data)))
	h.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q",
		strings.ReplaceAll(strings.ToLower(f.Model), " ", "-")+"_"+strconv.Itoa(f.Version)+"_"+f.Kind+"_"+f.SHA256[:8]+".bin"))
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write(f.Data)
}

func (s *Backend) yowFirmwareDelete(w http.ResponseWriter, r *http.Request, _ models.User) {
	// A damaged image must be deletable too, so it is not loaded first.
	sha := r.PathValue("sha256")
	if err := s.yow.stores.DeleteFirmware(r.Context(), sha); err != nil {
		internalError(w, yowNotFound(err))
		return
	}
	s.audit(r, 0, auditYowFirmwareDelete, "sha256="+sha)
	adminMsg(w, "The firmware image was deleted.")
}

// yowFirmwareSetClientCert stores the lookup settings an administrator supplies for one model: a
// TLS client certificate and key, the MAC address and secret of a real scale of that model, or
// both. No real scale's client identity ships with the server: an administrator must obtain it
// themselves. The key and the secret are never put in the audit detail, an error or a reply.
func (s *Backend) yowFirmwareSetClientCert(w http.ResponseWriter, r *http.Request, _ models.User) {
	var in apiclient.YOWFirmwareClientCert
	if !internalDecode(w, r, &in) {
		return
	}
	p, ok := yowprofile.Lookup(strings.TrimSpace(in.Model))
	if !ok {
		adminMsg(w, "Choose a model.")
		return
	}
	// What is not given keeps what is saved: the form sends only what the administrator filled in.
	id := s.cfg().yow.firmwareClientCerts[p.Name]
	id.Model = p.Name
	mac, secret := strings.TrimSpace(in.MAC), strings.TrimSpace(in.Secret)
	if (mac == "") != (secret == "") {
		adminMsg(w, "Give both the scale's MAC address and its secret, or neither.")
		return
	}
	if mac != "" {
		canonical, ok := yowprofile.CanonicalMAC(mac)
		if !ok || !firmwareSecretRE.MatchString(secret) {
			adminMsg(w, "Give a MAC address and a secret of 16 hexadecimal characters.")
			return
		}
		id.MAC, id.Secret = canonical, secret
	}
	if in.CertPEM != "" || in.KeyPEM != "" {
		if err := bridgeapi.ValidClientIdentity(in.CertPEM, in.KeyPEM); err != nil {
			adminMsg(w, "This is not a valid client certificate and key: "+err.Error()+".")
			return
		}
		id.CertPEM, id.KeyPEM = in.CertPEM, in.KeyPEM
	}
	if id.CertPEM == "" && id.MAC == "" {
		adminMsg(w, "Give the client certificate and its key, or the scale's MAC address and secret.")
		return
	}
	if err := s.saveFirmwareClientCert(r, p.Name, &id); err != nil {
		internalError(w, err)
		return
	}
	detail := "model=" + strconv.Quote(p.Name) + " action=set"
	if id.CertPEM != "" {
		detail += " cert=true"
	}
	if id.MAC != "" {
		detail += " device=" + id.MAC
	}
	s.audit(r, 0, auditYowFirmwareClientCert, detail)
	adminMsg(w, "The lookup settings were saved.")
}

// yowFirmwareClearClientCert removes a model's stored lookup settings (the certificate and key, and
// the scale's MAC address and secret).
func (s *Backend) yowFirmwareClearClientCert(w http.ResponseWriter, r *http.Request, _ models.User) {
	p, ok := yowprofile.Lookup(r.PathValue("model"))
	if !ok {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	if err := s.saveFirmwareClientCert(r, p.Name, nil); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditYowFirmwareClientCert, "model="+strconv.Quote(p.Name)+" action=clear")
	adminMsg(w, "The lookup settings were removed.")
}

// saveFirmwareClientCert sets or, when id is nil, clears one model's stored lookup settings and
// reloads the settings in force.
func (s *Backend) saveFirmwareClientCert(r *http.Request, model string, id *clientIdentity) error {
	ctx := r.Context()
	certs := map[string]clientIdentity{}
	for k, v := range s.cfg().yow.firmwareClientCerts {
		certs[k] = v
	}
	if id == nil {
		delete(certs, model)
	} else {
		certs[model] = *id
	}
	if err := s.store.PutSetting(ctx, settingFirmwareClientCerts, encodeFirmwareClientCerts(certs)); err != nil {
		return err
	}
	return s.reloadSettings(ctx)
}

// firmwareKey keeps one download of the same thing waiting at a time.
func firmwareKey(p firmwareJob) string {
	what := p.Model
	switch p.Mode {
	case bridgeapi.FirmwareKnown:
		what = p.Model + " " + strconv.Itoa(p.Version)
	case bridgeapi.FirmwareURL:
		sum := sha256.Sum256([]byte(p.URL))
		what = hex.EncodeToString(sum[:8])
	case bridgeapi.FirmwareLookup:
		if p.Identity != nil {
			what = p.Identity.MAC
		} else {
			what = "scale " + strconv.FormatInt(p.ScaleID, 10)
		}
	}
	return firmwareKeyPrefix + p.Mode + ":" + what
}

var firmwareModelNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 +_-]{0,23}$`)

const (
	firmwareBadValues = "Give a MAC address, a secret of 16 hexadecimal characters, a model code of 2 to 4 letters and 2 digits, and the reported firmware version."
	firmwareNoCode    = "Withings cannot be asked for this model: its form takes codes of 2 to 4 letters and 2 digits. Give the firmware address instead."
)

// firmwareRequest checks what an administrator typed and makes the job of it; refused is what to say.
func (s *Backend) firmwareRequest(ctx context.Context, in apiclient.YOWFirmwareFetch) (job firmwareJob, refused string, err error) {
	job.Mode = in.Mode
	name := strings.TrimSpace(in.Model)
	if p, ok := yowprofile.Lookup(name); ok {
		name = p.Name
	}
	switch in.Mode {
	case bridgeapi.FirmwareKnown:
		k, ok := knownImage(name, in.Version)
		if !ok {
			return job, "Choose a device and one of its versions.", nil
		}
		job.Model, job.Version = k.Device, k.Version
	case bridgeapi.FirmwarePinned:
		model, _, ok := stockOf(name)
		if !ok {
			return job, "Choose a model with a recipe.", nil
		}
		job.Model = model
	case bridgeapi.FirmwareURL:
		if !firmwareModelNameRE.MatchString(name) {
			return job, "Give the model a name of at most 24 letters, digits, spaces, '+', '_' and '-'.", nil
		}
		u, err := bridgeapi.ParseFirmwareURL(strings.TrimSpace(in.URL), "https")
		if err != nil {
			return job, "The address must be an https address on " + bridgeapi.FirmwareHost + ".", nil
		}
		job.Model, job.URL = name, u.String()
	case bridgeapi.FirmwareLookup:
		return s.firmwareLookupRequest(ctx, in)
	default:
		return job, "Choose how to fetch the firmware.", nil
	}
	return job, "", nil
}

func (s *Backend) firmwareLookupRequest(ctx context.Context, in apiclient.YOWFirmwareFetch) (job firmwareJob, refused string, err error) {
	job = firmwareJob{Mode: bridgeapi.FirmwareLookup, ManufacturerID: in.ManufacturerID}
	var id *bridgeapi.FirmwareIdentity
	if in.ScaleID != 0 {
		sc, err := s.yow.stores.ScaleByDevice(ctx, in.ScaleID)
		if errors.Is(err, yowstore.ErrNotFound) {
			return job, "That scale does not exist.", nil
		}
		if err != nil {
			return job, "", err
		}
		job.ScaleID, job.CurrentFirmware, job.Model = sc.DeviceID, in.CurrentFirmware, sc.Model
		id = scaleIdentity(sc, job)
	} else {
		mac, secret := strings.TrimSpace(in.MAC), strings.TrimSpace(in.Secret)
		code := strings.ToUpper(strings.TrimSpace(in.ModelCode))
		p, known := yowprofile.Lookup(code)
		if !known {
			p, known = yowprofile.Lookup(strings.TrimSpace(in.Model))
			if known {
				code = p.YOWKey
			}
		}
		// With no scale typed in, a lookup of the model uses the MAC address and secret an
		// administrator saved for it, when there are any.
		if mac == "" && secret == "" && known {
			if saved, ok := s.cfg().yow.firmwareClientCerts[p.Name]; ok && saved.MAC != "" && saved.Secret != "" {
				mac, secret = saved.MAC, saved.Secret
			}
		}
		cmac, _ := yowprofile.CanonicalMAC(mac) // one that is none is empty, which Valid refuses
		id = &bridgeapi.FirmwareIdentity{MAC: cmac, Secret: secret, ModelCode: code,
			CurrentFirmware: in.CurrentFirmware, ManufacturerID: in.ManufacturerID}
		job.Identity, job.Model = id, id.ModelCode
		if known {
			job.Model = p.Name
		}
	}
	if err := id.Valid(); err != nil {
		if p, ok := yowprofile.Lookup(id.ModelCode); ok && (bridgeapi.FirmwareIdentity{MAC: "000000000000", Secret: "0000000000000000", ModelCode: p.YOWKey}).Valid() != nil {
			return job, firmwareNoCode, nil
		}
		return job, firmwareBadValues, nil
	}
	if refused := s.firmwareCertRefusal(job.Model); refused != "" {
		return job, refused, nil
	}
	return job, "", nil
}

func (s *Backend) yowFirmwareFetch(w http.ResponseWriter, r *http.Request, u models.User) {
	if s.yowOff(w) {
		return
	}
	var in apiclient.YOWFirmwareFetch
	if !internalDecode(w, r, &in) {
		return
	}
	invalid := func(msg string) { internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, msg) }
	ctx := r.Context()
	if in.Mode == fetchAllKnown {
		s.fetchKnownFirmware(w, r, u)
		return
	}
	job, refused, err := s.firmwareRequest(ctx, in)
	if err != nil {
		internalError(w, err)
		return
	}
	if refused != "" {
		invalid(refused)
		return
	}
	job.By = u.ID
	queued, created, err := s.queueFirmware(r, job)
	if err != nil {
		firmwareQueueFailed(w, err)
		return
	}
	out := apiclient.YOWFirmwareFetched{Message: "The download was queued.", JobID: queued.PublicID}
	if !created {
		out.Message = "A download of this is already waiting."
	}
	internalJSON(w, http.StatusOK, out)
}

// queueFirmware queues the download an administrator asked for and audits it. A known image may wait
// for the others ahead of it.
func (s *Backend) queueFirmware(r *http.Request, job firmwareJob) (models.Job, bool, error) {
	key, wait := firmwareKey(job), firmwareAsked
	if job.Mode == bridgeapi.FirmwareKnown {
		wait = firmwareWanted
	}
	queued, created, err := s.enqueueJob(r.Context(), enqueueSpec{Kind: bridgeapi.KindFirmware, Origin: models.JobOriginAdmin, Interactive: true,
		Dedupe: key, Payload: job, Expires: wait})
	if err != nil {
		return queued, false, err
	}
	mode, what, _ := strings.Cut(strings.TrimPrefix(key, firmwareKeyPrefix), ":")
	s.audit(r, 0, auditYowFirmwareFetch, "mode="+mode+" what="+strconv.Quote(what)+" model="+strconv.Quote(job.Model))
	return queued, created, nil
}

func firmwareQueueFailed(w http.ResponseWriter, err error) {
	invalid := func(msg string) { internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, msg) }
	switch {
	case errors.Is(err, errNoWorker):
		invalid("No yow-firmware worker is running.") // a 5xx would not carry the reason
	case errors.Is(err, errKindPaused):
		invalid("Firmware downloads are paused on the Workers page.")
	case errors.Is(err, errTooManyJobs):
		internalFail(w, http.StatusTooManyRequests, apiclient.CodeThrottled, "Too many downloads are waiting; try again later.")
	default:
		internalError(w, err)
	}
}

// fetchKnownFirmware queues every known image that is not stored.
func (s *Backend) fetchKnownFirmware(w http.ResponseWriter, r *http.Request, u models.User) {
	all, err := s.yow.stores.ListFirmware(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	out := apiclient.YOWFirmwareFetched{Message: "Every known image is stored."}
	n := 0
	for _, k := range yowFirmwareCatalogue() {
		if knownStored(k, all) {
			continue
		}
		queued, created, err := s.queueFirmware(r, firmwareJob{Mode: bridgeapi.FirmwareKnown, Model: k.Device, Version: k.Version, By: u.ID})
		if err != nil {
			firmwareQueueFailed(w, err)
			return
		}
		if n == 0 {
			out.JobID = queued.PublicID
		}
		if created {
			n++
		}
	}
	switch {
	case n > 0:
		out.Message = fmt.Sprintf("%d downloads were queued.", n)
	case out.JobID != "":
		out.Message = "The missing images are already waiting."
	}
	internalJSON(w, http.StatusOK, out)
}
