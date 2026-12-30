package frontend

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/overlay/content"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// Admin -> Firmware overlays: the public content library (initially X.509 CA certificates) and the
// bindings of embedded overlay plans to content digests. The backend validates content, checks
// compatibility with the plan's adapter and stores everything.

const adminOverlaysPath = "/admin/overlays"

type overlaysView struct {
	Contents []overlayContentRow
	Plans    []overlayPlanRow
	Stale    []overlayBindingRow
}

type overlayContentRow struct {
	SHA256, Short, MediaType, Source, DeviceFolder, At, User, UsedBy string
	Size                                                             int64
	Used, FromInit                                                   bool
}

type overlayContentOption struct {
	SHA256, Label string
}

type overlayBindingRow struct {
	apiclient.OverlayBinding
	Short, OutputShort, RecipeLabel, At string
}

type overlayPlanRow struct {
	ID, Adapter, RecipeLabel, OutputSHA256, OutputShort string
	Version                                             int
	Compatible                                          []overlayContentOption
	InitContent                                         *overlayContentOption
	Binding                                             *overlayBindingRow
}

var overlaySHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (s *Frontend) adminOverlayRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/overlays", s.admin(s.adminOverlaysPage))
	mux.HandleFunc("POST /admin/overlays/content", s.admin(s.adminOverlayUpload))
	mux.HandleFunc("POST /admin/overlays/content/{sha256}/delete", s.admin(s.adminOverlayDeleteContent))
	mux.HandleFunc("POST /admin/overlays/plans/{planID}/bind", s.admin(s.adminOverlayBind))
	mux.HandleFunc("POST /admin/overlays/plans/{planID}/delete", s.admin(s.adminOverlayUnbind))
}

func overlayRecipeLabel(model string, stock uint32, id string) string {
	return fmt.Sprintf("%s %d/%s", model, stock, id)
}

func overlayBindingRowOf(b apiclient.OverlayBinding, u models.User) overlayBindingRow {
	return overlayBindingRow{OverlayBinding: b, Short: shortHash(b.ContentSHA256), OutputShort: shortHash(b.Recipe.OutputSHA256),
		RecipeLabel: overlayRecipeLabel(b.Recipe.Model, b.Recipe.StockVersion, b.Recipe.ID),
		At:          whenIn(time.Unix(b.CreatedAt, 0), u)}
}

func (s *Frontend) adminOverlaysPage(w http.ResponseWriter, r *http.Request, u models.User) {
	page, err := s.api.AdminOverlays(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	v := &overlaysView{}
	byDigest := map[string]apiclient.OverlayContentInfo{}
	for _, x := range page.Contents {
		byDigest[x.SHA256] = x
		v.Contents = append(v.Contents, overlayContentRow{SHA256: x.SHA256, Short: shortHash(x.SHA256), MediaType: x.MediaType,
			Source: x.Source, DeviceFolder: x.DeviceFolder, Size: x.Size, At: whenIn(time.Unix(x.UploadedAt, 0), u),
			User: x.User, UsedBy: strings.Join(x.UsedBy, ", "), Used: len(x.UsedBy) > 0, FromInit: x.Source == "init"})
	}
	for _, p := range page.Plans {
		row := overlayPlanRow{ID: p.ID, Version: p.Version, Adapter: p.Adapter,
			RecipeLabel:  overlayRecipeLabel(p.Recipe.Model, p.Recipe.StockVersion, p.Recipe.ID),
			OutputSHA256: p.Recipe.OutputSHA256, OutputShort: shortHash(p.Recipe.OutputSHA256)}
		for _, sha := range p.Compatible {
			if x, ok := byDigest[sha]; ok && x.Source == "init" {
				continue // init content is shown as the plan's toggle when it belongs to it
			}
			label := shortHash(sha)
			if x, ok := byDigest[sha]; ok {
				label = fmt.Sprintf("%s (%s)", shortHash(sha), byteSize(x.Size))
			}
			row.Compatible = append(row.Compatible, overlayContentOption{SHA256: sha, Label: label})
		}
		if p.InitContent != "" {
			label := shortHash(p.InitContent)
			if x, ok := byDigest[p.InitContent]; ok {
				label = fmt.Sprintf("%s (secrets init: %s)", shortHash(p.InitContent), x.DeviceFolder)
			}
			row.InitContent = &overlayContentOption{SHA256: p.InitContent, Label: label}
		}
		if p.Binding != nil {
			b := overlayBindingRowOf(*p.Binding, u)
			row.Binding = &b
		}
		v.Plans = append(v.Plans, row)
	}
	for _, b := range page.Stale {
		v.Stale = append(v.Stale, overlayBindingRowOf(b, u))
	}
	s.render(w, "admin_overlays.html", http.StatusOK, pageData{Title: "Firmware overlays · DexaFix", Tab: "admin", Section: "overlays",
		User: &u, Msg: flashParam(r), Timezone: u.Location().String(), Overlays: v})
}

func byteSize(n int64) string {
	if n == 1 {
		return "1 byte"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

var (
	errOverlayUploadTooLarge   = errors.New("the certificate is too large")
	errOverlayUploadUnreadable = errors.New("the certificate could not be read")
)

// readOverlayUpload reads the certificate from the overlay content form, urlencoded or multipart.
// The uploaded file and the pasted text are held in memory only, each at most content.MaxBytes.
func readOverlayUpload(r *http.Request) ([]byte, error) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		return []byte(r.PostFormValue("content_pem")), nil
	}
	parts, err := r.MultipartReader()
	if err != nil {
		return nil, errOverlayUploadUnreadable
	}
	var file, pasted []byte
	for {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errOverlayUploadUnreadable
		}
		data, err := io.ReadAll(io.LimitReader(part, content.MaxBytes+1))
		if err != nil {
			return nil, errOverlayUploadUnreadable
		}
		if len(data) > content.MaxBytes {
			return nil, errOverlayUploadTooLarge
		}
		switch part.FormName() {
		case "content_file":
			file = data
		case "content_pem":
			pasted = data
		}
	}
	if len(file) > 0 {
		return file, nil
	}
	return pasted, nil
}

func (s *Frontend) adminOverlayUpload(w http.ResponseWriter, r *http.Request, _ models.User) {
	data, err := readOverlayUpload(r)
	if err != nil {
		msg := "The certificate could not be read."
		if errors.Is(err, errOverlayUploadTooLarge) {
			msg = "The certificate file is too large."
		}
		s.adminSaid(w, r, adminOverlaysPath, msg, nil)
		return
	}
	if len(bytes.TrimSpace(data)) == 0 {
		s.adminSaid(w, r, adminOverlaysPath, "Choose a certificate file or paste a certificate.", nil)
		return
	}
	res, err := s.api.AdminUploadOverlayContent(r.Context(), data)
	s.adminSaid(w, r, adminOverlaysPath, res.Message, err)
}

func (s *Frontend) adminOverlayDeleteContent(w http.ResponseWriter, r *http.Request, _ models.User) {
	sha := r.PathValue("sha256")
	if !overlaySHA256.MatchString(sha) {
		http.NotFound(w, r)
		return
	}
	res, err := s.api.AdminDeleteOverlayContent(r.Context(), sha)
	s.adminSaid(w, r, adminOverlaysPath, res.Message, err)
}

func (s *Frontend) adminOverlayBind(w http.ResponseWriter, r *http.Request, _ models.User) {
	digest := strings.TrimSpace(r.PostFormValue("content"))
	if digest == "" {
		s.adminSaid(w, r, adminOverlaysPath, "Choose the content to bind.", nil)
		return
	}
	res, err := s.api.AdminBindOverlay(r.Context(), r.PathValue("planID"), digest)
	s.adminSaid(w, r, adminOverlaysPath, res.Message, err)
}

func (s *Frontend) adminOverlayUnbind(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminUnbindOverlay(r.Context(), r.PathValue("planID"))
	s.adminSaid(w, r, adminOverlaysPath, res.Message, err)
}
