package frontend

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// Settings -> Shares: what the person lets others read. The backend decides what may be shared and
// with whom.

const shareAsksCode = "Sharing health data asks for your two-step code."

type sharesView struct {
	CanShare bool
	New      shareFormView
	Rows     []shareRow
}

type shareFormView struct {
	Action, Email, Since, EndsOn string
	IsNew                        bool
	Groups                       []shareGroup
}

type shareGroup struct {
	Name    string
	Options []shareOption
}

type shareOption struct {
	Key, Label string
	Checked    bool
}

type shareRow struct {
	ID                          int64
	Name, Email, State, Metrics string
	From, Until, Viewed, Lapses string
	Declined, CanResend, Open   bool
	Edit                        shareFormView
}

// shareTyped is a form that was refused, to be shown again. id is 0 for the form of a new share.
type shareTyped struct {
	id int64
	f  apiclient.ShareForm
}

func (s *Frontend) shareRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /u/{id}/settings/shares", s.user(func(w http.ResponseWriter, r *http.Request, u models.User) {
		s.sharesPage(w, r, u, "", flashParam(r), nil, http.StatusOK)
	}))
	mux.HandleFunc("POST /u/{id}/settings/shares", s.user(s.shareCreate))
	mux.HandleFunc("POST /u/{id}/settings/shares/{item}", s.user(s.shareUpdate))
	mux.HandleFunc("POST /u/{id}/settings/shares/{item}/resend", s.user(s.shareResend))
	mux.HandleFunc("POST /u/{id}/settings/shares/{item}/delete", s.user(s.shareRevoke))
	mux.HandleFunc("GET /u/{id}/settings/shares/verify", s.user(s.shareVerifyPage))
	mux.HandleFunc("POST /u/{id}/settings/shares/verify", s.user(s.shareVerify))
}

// metricLabels names the shared metrics, in the order of the form.
func metricLabels(keys []string) string {
	var out []string
	for _, m := range models.ShareMetrics {
		if slices.Contains(keys, m.Key) {
			out = append(out, m.Label)
		}
	}
	return strings.Join(out, ", ")
}

func shareStateWords(state string) string {
	switch state {
	case models.SharePending:
		return "Waiting for an answer"
	case models.ShareActive:
		return "Active"
	case models.ShareDeclined:
		return "Declined"
	case apiclient.ShareExpired:
		return "Not answered in time"
	case apiclient.ShareEnded:
		return "Ended"
	}
	return state
}

// lastDay is the last day a share that stops at end works, in loc.
func lastDay(end time.Time, loc *time.Location) string {
	return end.Add(-time.Second).In(loc).Format(dateLayout)
}

func newShareForm(action string, isNew bool, f apiclient.ShareForm) shareFormView {
	v := shareFormView{Action: action, IsNew: isNew, Email: f.Email, Since: f.Since, EndsOn: f.EndsOn}
	for _, m := range models.ShareMetrics {
		if len(v.Groups) == 0 || v.Groups[len(v.Groups)-1].Name != m.Group {
			v.Groups = append(v.Groups, shareGroup{Name: m.Group})
		}
		g := &v.Groups[len(v.Groups)-1]
		g.Options = append(g.Options, shareOption{Key: m.Key, Label: m.Label, Checked: slices.Contains(f.Metrics, m.Key)})
	}
	return v
}

func (s *Frontend) sharesPage(w http.ResponseWriter, r *http.Request, u models.User, errMsg, saved string, typed *shareTyped, status int) {
	pg, err := s.api.Shares(r.Context(), u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	base := userPath(u.ID, "settings/shares")
	var fresh apiclient.ShareForm // nothing is ticked beforehand
	if typed != nil && typed.id == 0 {
		fresh = typed.f
	}
	v := &sharesView{CanShare: pg.CanShare, New: newShareForm(base, true, fresh)}
	for _, x := range pg.Shares {
		row := shareRow{ID: x.ID, Name: x.Recipient, Email: x.Email, State: shareStateWords(x.State), Metrics: metricLabels(x.Metrics),
			From: "Everything", Until: "You stop it", Declined: x.State == models.ShareDeclined,
			CanResend: pg.CanShare && (x.State == models.SharePending || x.State == apiclient.ShareExpired)}
		if row.Name == "" {
			row.Name = x.Email
		}
		form := apiclient.ShareForm{Metrics: x.Metrics}
		if x.Since != nil { // a date, kept as midnight UTC
			form.Since = x.Since.UTC().Format(dateLayout)
			row.From = form.Since
		}
		if x.EndsAt != nil {
			form.EndsOn = lastDay(*x.EndsAt, u.Location())
			row.Until = form.EndsOn
		}
		if x.ViewedAt != nil {
			row.Viewed = whenIn(*x.ViewedAt, u)
		}
		if x.State == models.SharePending {
			row.Lapses = whenIn(x.ExpiresAt, u)
		}
		if typed != nil && typed.id == x.ID {
			form, row.Open = typed.f, true
		}
		row.Edit = newShareForm(base+"/"+strconv.FormatInt(x.ID, 10), false, form)
		v.Rows = append(v.Rows, row)
	}
	s.render(w, "settings.html", status, pageData{
		Title: u.DisplayName() + " · settings", Tab: "settings", Section: sectionShares, User: &u, Error: errMsg, Saved: saved,
		Shares: v,
	})
}

// shareDone answers a change of a share: back to the list, to the code page, or the list again with
// the reason and what was typed.
func (s *Frontend) shareDone(w http.ResponseWriter, r *http.Request, u models.User, saved string, typed *shareTyped, err error) {
	if err == nil {
		savedRedirect(w, r, userPath(u.ID, "settings/shares"), saved)
		return
	}
	status := http.StatusUnprocessableEntity
	switch {
	case apiclient.IsCode(err, apiclient.CodeStepUp):
		http.Redirect(w, r, userPath(u.ID, "settings/shares/verify"), http.StatusSeeOther)
		return
	case apiclient.IsCode(err, apiclient.CodeThrottled):
		status = http.StatusTooManyRequests
	case !apiclient.IsCode(err, apiclient.CodeInvalid) && !apiclient.IsCode(err, apiclient.CodeExists) && !apiclient.IsCode(err, apiclient.CodeUnavailable):
		s.fail(w, err)
		return
	}
	s.sharesPage(w, r, u, err.Error(), "", typed, status)
}

// shareFormOf reads the form of a share.
func shareFormOf(r *http.Request) apiclient.ShareForm {
	_ = r.ParseForm() // an unreadable form is an empty one, which the backend refuses
	return apiclient.ShareForm{Metrics: r.PostForm["metric"], Since: r.PostFormValue("since"), EndsOn: r.PostFormValue("ends_on")}
}

func (s *Frontend) shareCreate(w http.ResponseWriter, r *http.Request, u models.User) {
	f := shareFormOf(r)
	f.Email = strings.TrimSpace(r.PostFormValue("email"))
	s.shareDone(w, r, u, "The invitation is on its way.", &shareTyped{f: f}, s.api.CreateShare(r.Context(), u.ID, f))
}

func (s *Frontend) shareUpdate(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := pathNumber(w, r, "item")
	if !ok {
		return
	}
	f := shareFormOf(r)
	s.shareDone(w, r, u, "Share changed.", &shareTyped{id: id, f: f}, s.api.UpdateShare(r.Context(), u.ID, id, f))
}

func (s *Frontend) shareResend(w http.ResponseWriter, r *http.Request, u models.User) {
	if id, ok := pathNumber(w, r, "item"); ok {
		s.shareDone(w, r, u, "Sent again.", nil, s.api.ResendShare(r.Context(), u.ID, id))
	}
}

func (s *Frontend) shareRevoke(w http.ResponseWriter, r *http.Request, u models.User) {
	if id, ok := pathNumber(w, r, "item"); ok {
		s.shareDone(w, r, u, "You stopped sharing.", nil, s.api.RevokeShare(r.Context(), u.ID, id))
	}
}

// shareVerifyPage asks for the two-step code that sharing needs.
func (s *Frontend) shareVerifyPage(w http.ResponseWriter, r *http.Request, u models.User) {
	need, err := s.api.StepUp(r.Context(), u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !need {
		http.Redirect(w, r, userPath(u.ID, "settings/shares"), http.StatusSeeOther)
		return
	}
	s.renderSecondStep(w, twoFactorView{Mode: "admin", Action: userPath(u.ID, "settings/shares/verify"), Why: shareAsksCode}, http.StatusOK)
}

// shareVerify checks the code and goes back, where the change is made again.
func (s *Frontend) shareVerify(w http.ResponseWriter, r *http.Request, u models.User) {
	o, err := s.api.StepUpVerify(r.Context(), u.ID, r.PostFormValue("code"))
	switch {
	case err != nil:
		s.fail(w, err)
	case o.Redirect != "": // the backend's own way back is not this page
		savedRedirect(w, r, userPath(u.ID, "settings/shares"), "Code accepted. Make the change again.")
	default:
		s.renderSecondStep(w, twoFactorView{Mode: o.Mode, Error: o.Error, Action: userPath(u.ID, "settings/shares/verify"), Why: shareAsksCode}, o.Status)
	}
}
