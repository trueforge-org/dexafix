package mainbackend

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/overlay"
	"github.com/trueforge-org/dexafix/pkg/overlay/catalog"
	"github.com/trueforge-org/dexafix/pkg/overlay/content"
	"github.com/trueforge-org/dexafix/pkg/overlay/x509anchor"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// The administrator's overlay library and plan-to-content bindings. Plans are supplied by code from
// the embedded catalog; content is public immutable data identified by its SHA-256. There is no
// image here: compatibility is checked with overlay.Adapter.Check before a binding is stored.

const (
	overlayPath = apiclient.Prefix + "/admin/overlays"

	auditOverlayContentAdded   = "overlay.content_added"
	auditOverlayContentDeleted = "overlay.content_deleted"
	auditOverlayBound          = "overlay.bound"
	auditOverlayUnbound        = "overlay.unbound"

	overlayUploadedMsg  = "The overlay content was added."
	overlayDeletedMsg   = "The overlay content was deleted."
	overlayBoundMsg     = "The overlay was saved."
	overlayUnboundMsg   = "The overlay was removed."
	overlayInUseMsg     = "The overlay content is used by an overlay; remove that overlay first."
	overlayInitMsg      = "This overlay content is supplied by secrets init and cannot be deleted."
	overlayDuplicateMsg = "That overlay content is already in the library."
)

func init() {
	auditLabels[auditOverlayContentAdded] = "Overlay content added"
	auditLabels[auditOverlayContentDeleted] = "Overlay content deleted"
	auditLabels[auditOverlayBound] = "Overlay bound"
	auditLabels[auditOverlayUnbound] = "Overlay removed"
}

// overlayPlansCatalog is the embedded catalog of plans; tests supply synthetic plans.
var overlayPlansCatalog = func() catalog.Catalog { return must.Value(catalog.Embedded()) }

// overlayAdapters are the adapters registered in code, by the name plans use.
var overlayAdapters = map[string]overlay.Adapter{
	x509anchor.Name: x509anchor.Adapter{},
}

var overlaySHA256RE = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (s *Backend) overlayAdminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+overlayPath, s.internalAdmin(s.overlayAdminList))
	mux.HandleFunc("POST "+overlayPath+"/content", s.internalAdmin(s.overlayUploadContent))
	mux.HandleFunc("DELETE "+overlayPath+"/content/{sha256}", s.internalAdmin(s.overlayDeleteContent))
	mux.HandleFunc("POST "+overlayPath+"/plans/{planId}/bind", s.internalAdmin(s.overlayBind))
	mux.HandleFunc("DELETE "+overlayPath+"/plans/{planId}/bind", s.internalAdmin(s.overlayUnbind))
}

func overlayRecipeRef(r overlay.RecipeRef) apiclient.OverlayRecipeRef {
	return apiclient.OverlayRecipeRef{Model: r.Model, StockVersion: r.StockVersion, ID: r.ID, OutputSHA256: r.OutputSHA256}
}

func overlayBindingView(b store.Overlay, names map[int64]models.User) apiclient.OverlayBinding {
	v := apiclient.OverlayBinding{PlanID: b.PlanID, PlanVersion: b.PlanVersion, Adapter: b.Adapter,
		Recipe:        apiclient.OverlayRecipeRef{Model: b.RecipeModel, StockVersion: b.RecipeStockVersion, ID: b.RecipeID, OutputSHA256: b.OutputSHA256},
		ContentSHA256: b.ContentSHA256, CreatedAt: b.CreatedAt.Unix(), CreatedBy: b.CreatedBy}
	if u, ok := names[b.CreatedBy]; ok {
		v.User = userDisplayName(u)
	}
	return v
}

func (s *Backend) overlayAdminList(w http.ResponseWriter, r *http.Request, _ models.User) {
	ctx := r.Context()
	contents, err := s.store.ListOverlayContents(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	bindings, err := s.store.ListOverlays(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	names, err := s.userNames(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	out := apiclient.AdminOverlays{Contents: []apiclient.OverlayContentInfo{}, Plans: []apiclient.OverlayPlan{}, Stale: []apiclient.OverlayBinding{}}
	usedBy := map[string][]string{}
	for _, b := range bindings {
		usedBy[b.ContentSHA256] = append(usedBy[b.ContentSHA256], b.PlanID)
	}
	for _, c := range contents {
		x := apiclient.OverlayContentInfo{SHA256: c.SHA256, MediaType: c.MediaType, Size: c.Size, Source: c.Source,
			DeviceFolder: c.DeviceFolder, UploadedAt: c.UploadedAt.Unix(), UploadedBy: c.UploadedBy, UsedBy: usedBy[c.SHA256]}
		if u, ok := names[c.UploadedBy]; ok {
			x.User = userDisplayName(u)
		}
		out.Contents = append(out.Contents, x)
	}
	byPlan := map[string]store.Overlay{}
	for _, b := range bindings {
		byPlan[b.PlanID] = b
	}
	current := map[string]bool{}
	for _, p := range overlayPlansCatalog().Plans() {
		adapter, ok := overlayAdapters[p.Adapter]
		if !ok {
			continue // a plan whose adapter is not registered is not applicable
		}
		current[p.ID] = true
		pv := apiclient.OverlayPlan{ID: p.ID, Version: p.Version, Adapter: p.Adapter, Recipe: overlayRecipeRef(p.Recipe)}
		folder := overlayPlanDeviceFolder(p)
		for _, c := range contents {
			if adapter.Check(p, overlay.Content{MediaType: c.MediaType, Data: c.Data}) != nil {
				continue
			}
			pv.Compatible = append(pv.Compatible, c.SHA256)
			if pv.InitContent == "" && c.Source == store.OverlaySourceInit && c.DeviceFolder == folder {
				pv.InitContent = c.SHA256
			}
		}
		if b, ok := byPlan[p.ID]; ok {
			bv := overlayBindingView(b, names)
			bv.Current = b.PlanVersion == p.Version && b.Adapter == p.Adapter &&
				b.RecipeModel == p.Recipe.Model && b.RecipeStockVersion == p.Recipe.StockVersion &&
				b.RecipeID == p.Recipe.ID && b.OutputSHA256 == p.Recipe.OutputSHA256
			pv.Binding = &bv
		}
		out.Plans = append(out.Plans, pv)
	}
	for _, b := range bindings {
		if current[b.PlanID] {
			continue
		}
		out.Stale = append(out.Stale, overlayBindingView(b, names))
	}
	internalJSON(w, http.StatusOK, out)
}

func overlayContentError(err error) string {
	switch {
	case errors.Is(err, content.ErrEmpty):
		return "Choose a certificate file or paste a certificate."
	case errors.Is(err, content.ErrTooLarge):
		return "The certificate is too large; the limit is 64 KiB."
	case errors.Is(err, content.ErrPrivateKey):
		return "Private keys are not accepted; upload the certificate only."
	default:
		return "That file is not a PEM or DER certificate."
	}
}

func (s *Backend) overlayUploadContent(w http.ResponseWriter, r *http.Request, u models.User) {
	var in apiclient.OverlayContentUpload
	if !internalDecode(w, r, &in) {
		return
	}
	der, err := content.Certificate(in.Data)
	if err != nil {
		adminMsg(w, overlayContentError(err))
		return
	}
	c := store.OverlayContent{SHA256: content.SHA256(der), MediaType: content.MediaTypeX509CA, Data: der,
		Source: store.OverlaySourceUpload, UploadedBy: u.ID}
	if err := s.store.PutOverlayContent(r.Context(), c); err != nil {
		if errors.Is(err, store.ErrExists) {
			adminMsg(w, overlayDuplicateMsg)
			return
		}
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditOverlayContentAdded, "sha256="+c.SHA256+" size="+strconv.Itoa(len(der)))
	adminMsg(w, overlayUploadedMsg)
}

func (s *Backend) overlayDeleteContent(w http.ResponseWriter, r *http.Request, _ models.User) {
	sha := r.PathValue("sha256")
	if !overlaySHA256RE.MatchString(sha) {
		internalError(w, store.ErrNotFound)
		return
	}
	if err := s.store.DeleteOverlayContent(r.Context(), sha); err != nil {
		if errors.Is(err, store.ErrOverlayContentFromInit) {
			adminMsg(w, overlayInitMsg)
			return
		}
		if errors.Is(err, store.ErrOverlayContentUsed) {
			adminMsg(w, overlayInUseMsg)
			return
		}
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditOverlayContentDeleted, "sha256="+sha)
	adminMsg(w, overlayDeletedMsg)
}

func (s *Backend) overlayBind(w http.ResponseWriter, r *http.Request, u models.User) {
	var in apiclient.OverlayBind
	if !internalDecode(w, r, &in) {
		return
	}
	planID := r.PathValue("planId")
	plan, ok := overlayPlansCatalog().Get(planID)
	if !ok || !catalog.ValidID(planID) {
		adminMsg(w, "The overlay plan is not in the catalog.")
		return
	}
	adapter, ok := overlayAdapters[plan.Adapter]
	if !ok {
		adminMsg(w, "The plan's adapter is not available on this server.")
		return
	}
	if !overlaySHA256RE.MatchString(in.ContentSHA256) {
		adminMsg(w, "Choose the content to bind.")
		return
	}
	c, err := s.store.GetOverlayContent(r.Context(), in.ContentSHA256)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			adminMsg(w, "The overlay content is not in the library.")
			return
		}
		internalError(w, err)
		return
	}
	if err := adapter.Check(plan, overlay.Content{MediaType: c.MediaType, Data: c.Data}); err != nil {
		adminMsg(w, "The content is not compatible with this plan: "+err.Error()+".")
		return
	}
	o := store.Overlay{PlanID: plan.ID, PlanVersion: plan.Version, Adapter: plan.Adapter,
		RecipeModel: plan.Recipe.Model, RecipeStockVersion: plan.Recipe.StockVersion, RecipeID: plan.Recipe.ID,
		OutputSHA256: plan.Recipe.OutputSHA256, ContentSHA256: c.SHA256, CreatedBy: u.ID}
	if err := s.store.PutOverlay(r.Context(), o); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditOverlayBound, overlayDetail(o))
	adminMsg(w, overlayBoundMsg)
}

func (s *Backend) overlayUnbind(w http.ResponseWriter, r *http.Request, _ models.User) {
	planID := r.PathValue("planId")
	if !catalog.ValidID(planID) {
		internalError(w, store.ErrNotFound)
		return
	}
	if err := s.store.DeleteOverlay(r.Context(), planID); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditOverlayUnbound, "plan="+strconv.Quote(planID))
	adminMsg(w, overlayUnboundMsg)
}

func overlayDetail(o store.Overlay) string {
	return "plan=" + strconv.Quote(o.PlanID) + " version=" + strconv.Itoa(o.PlanVersion) +
		" output=" + o.OutputSHA256 + " content=" + o.ContentSHA256
}

// overlayPlanDeviceFolder names the secrets init device folder whose CA belongs to a plan. A plan id
// ending in -ca-<use> (for example -ca-wup01 for the Sleep mat's second CA) uses that folder; any
// other plan uses the recipe model's folder.
func overlayPlanDeviceFolder(p overlay.Plan) string {
	if i := strings.LastIndex(p.ID, "-ca-"); i >= 0 {
		if use := strings.ToLower(strings.TrimSpace(p.ID[i+len("-ca-"):])); use != "" {
			return use
		}
	}
	return strings.ToLower(strings.TrimSpace(p.Recipe.Model))
}
