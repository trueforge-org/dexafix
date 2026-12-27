package frontend

import (
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// The import of a YourOwnWeigh backup: choose the file, look at what it holds and who gets what, and
// confirm. Nothing is stored before the confirmation, and the backend checks everything again.

// importPath is where the forms of an import are posted: see limitBody.
var importPath = regexp.MustCompile(`^/u/[0-9]+/households/[0-9]+/import(/confirm)?$`)

type importView struct {
	ID      int64
	Name    string
	Preview *apiclient.ImportPreview
	People  []importRow
}

type importRow struct {
	apiclient.ImportPerson
	Span string
}

func (s *Frontend) importRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /u/{id}/households/{hid}/import", s.user(s.importPage))
	mux.HandleFunc("POST /u/{id}/households/{hid}/import", s.user(s.importPreview))
	mux.HandleFunc("POST /u/{id}/households/{hid}/import/confirm", s.user(s.importConfirm))
}

func importVerifyPath(userID, householdID int64) string {
	return householdPath(userID, householdID) + "/verify?back=import"
}

// importOwner is the household of the path, for its owners; to others the page does not exist.
func (s *Frontend) importOwner(w http.ResponseWriter, r *http.Request, u models.User) (apiclient.HouseholdView, bool) {
	hid, ok := pathNumber(w, r, "hid")
	if !ok {
		return apiclient.HouseholdView{}, false
	}
	h, err := s.api.Household(r.Context(), u.ID, hid)
	if err != nil {
		s.fail(w, err)
		return h, false
	}
	if !h.Owner {
		http.NotFound(w, r)
		return h, false
	}
	return h, true
}

func (s *Frontend) importRender(w http.ResponseWriter, r *http.Request, u models.User, v *importView) {
	s.render(w, "household_import.html", http.StatusOK, pageData{
		Title: u.DisplayName() + " · Import", Tab: "households", User: &u, Msg: flashParam(r), Timezone: u.Location().String(), Import: v,
	})
}

func (s *Frontend) importPage(w http.ResponseWriter, r *http.Request, u models.User) {
	h, ok := s.importOwner(w, r, u)
	if !ok {
		return
	}
	// The code is asked before the file is chosen, so that it does not have to be chosen twice.
	need, err := s.api.StepUp(r.Context(), u.ID)
	switch {
	case err != nil:
		s.fail(w, err)
	case need:
		http.Redirect(w, r, importVerifyPath(u.ID, h.ID), http.StatusSeeOther)
	default:
		s.importRender(w, r, u, &importView{ID: h.ID, Name: h.Name})
	}
}

// importFile reads the file of the upload into memory, never to disk: it holds secrets.
func importFile(r *http.Request) ([]byte, error) {
	parts, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	for {
		p, err := parts.NextPart()
		if err != nil {
			return nil, err
		}
		if p.FormName() != "backup" {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(p, apiclient.MaxImportFile+1))
		if err == nil && len(data) > apiclient.MaxImportFile {
			err = errors.New("too large")
		}
		return data, err
	}
}

func (s *Frontend) importPreview(w http.ResponseWriter, r *http.Request, u models.User) {
	h, ok := s.importOwner(w, r, u)
	if !ok {
		return
	}
	back := householdPath(u.ID, h.ID) + "/import"
	data, err := importFile(r)
	if err != nil {
		s.devicesDone(w, r, back, apiclient.DeviceResult{Message: "Choose a backup file of at most 10 MiB."}, nil)
		return
	}
	p, err := s.api.HouseholdImportPreview(r.Context(), u.ID, h.ID, data)
	if apiclient.IsCode(err, apiclient.CodeStepUp) {
		http.Redirect(w, r, importVerifyPath(u.ID, h.ID), http.StatusSeeOther)
		return
	}
	if err != nil {
		s.devicesDone(w, r, back, apiclient.DeviceResult{}, err)
		return
	}
	v := &importView{ID: h.ID, Name: h.Name, Preview: &p}
	for _, x := range p.People {
		row := importRow{ImportPerson: x}
		if x.From != nil {
			row.Span = x.From.In(u.Location()).Format("2006-01-02") + " to " + x.To.In(u.Location()).Format("2006-01-02")
		}
		v.People = append(v.People, row)
	}
	s.importRender(w, r, u, v)
}

func (s *Frontend) importConfirm(w http.ResponseWriter, r *http.Request, u models.User) {
	hid, ok := pathNumber(w, r, "hid")
	if !ok {
		return
	}
	back := householdPath(u.ID, hid) + "/import"
	if err := r.ParseForm(); err != nil {
		s.devicesDone(w, r, back, apiclient.DeviceResult{Message: "The import is too large. Choose the file again."}, nil)
		return
	}
	in := apiclient.ImportConfirm{Data: r.PostFormValue("data"), Current: r.PostFormValue("current"), People: map[int64]int64{}}
	for name := range r.PostForm {
		if id, ok := strings.CutPrefix(name, "to_"); ok {
			person, err := strconv.ParseInt(id, 10, 64)
			to, err2 := strconv.ParseInt(r.PostForm.Get(name), 10, 64)
			if err == nil && err2 == nil { // "Skip" is empty
				in.People[person] = to
			}
		}
	}
	res, err := s.api.HouseholdImport(r.Context(), u.ID, hid, in)
	if apiclient.IsCode(err, apiclient.CodeStepUp) {
		http.Redirect(w, r, importVerifyPath(u.ID, hid), http.StatusSeeOther)
		return
	}
	s.devicesDone(w, r, back, res, err)
}
