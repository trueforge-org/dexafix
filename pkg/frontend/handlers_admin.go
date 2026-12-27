package frontend

import (
	"net/http"
	"runtime"
	"strconv"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// The Admin pages. The frontend parses the forms and renders the pages; the backend (internal_admin.go)
// does every check and change. Their data comes from one call, of which each page shows its part, and
// the frontend adds only what it alone knows: its own version and whether its listener could bind.

// The pages that admin.html draws besides the overview at /admin. A change is answered on the page
// its form is on.
const (
	adminUsersPath        = "/admin/users"
	adminSignInPath       = "/admin/sign-in"
	adminServerPath       = "/admin/server"
	adminIntegrationsPath = "/admin/integrations"
	adminSitePath         = "/admin/site"
)

type (
	resetLinkView = apiclient.ResetLink
)

// adminView is the data of the Admin pages: the backend's page plus the frontend's own parts.
type adminView struct {
	apiclient.AdminPage
	Version   string
	GoVersion string
	TLS       tlsView
	ResetLink *resetLinkView
}

func (s *Frontend) adminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin", s.admin(s.adminHome))
	for _, section := range []string{"users", "sign-in", "server", "integrations", "site", "audit"} {
		mux.HandleFunc("GET /admin/"+section, s.admin(func(w http.ResponseWriter, r *http.Request, u models.User) {
			s.renderAdmin(w, r, u, section, nil)
		}))
	}
	mux.HandleFunc("POST /admin/users", s.admin(s.adminAddUser))
	mux.HandleFunc("POST /admin/users/{id}/role", s.admin(s.adminSetRole))
	mux.HandleFunc("POST /admin/users/{id}/strengthlevel", s.admin(s.adminSetStrengthLevel))
	mux.HandleFunc("POST /admin/users/{id}/strengthlevel-bulk", s.admin(s.adminSetStrengthLevelBulk))
	mux.HandleFunc("POST /admin/users/{id}/withings-auto", s.admin(s.adminSetWithingsAuto))
	mux.HandleFunc("POST /admin/users/{id}/withings-verbose", s.admin(s.adminSetWithingsVerbose))
	mux.HandleFunc("POST /admin/users/{id}/strengthlevel-push", s.admin(s.adminSetStrengthLevelPush))
	mux.HandleFunc("POST /admin/users/{id}/password", s.admin(s.adminSetPassword))
	mux.HandleFunc("POST /admin/users/{id}/delete", s.admin(s.adminDeleteUser))
	mux.HandleFunc("POST /admin/users/{id}/review", s.admin(s.adminMakeReviewUser))
	mux.HandleFunc("POST /admin/users/{id}/review/refresh", s.admin(s.adminRefreshReviewData))
	mux.HandleFunc("POST /admin/users/{id}/review/stop", s.admin(s.adminStopReviewUser))
	mux.HandleFunc("POST /admin/password-login", s.admin(s.adminPasswordLogin))
	s.adminSettingRoutes(mux)
	s.adminWorkerRoutes(mux)
	s.yowScaleRoutes(mux)
	s.withingsModelRoutes(mux)
	s.adminTLSRoutes(mux)
	mux.HandleFunc("POST /admin/signup", s.admin(s.adminSignup))
	mux.HandleFunc("POST /admin/providers", s.admin(s.adminSaveProvider))
	mux.HandleFunc("POST /admin/providers/{slug}/delete", s.admin(s.adminDeleteProvider))
	mux.HandleFunc("POST /admin/withings", s.admin(s.adminSaveWithings))
}

// admin restricts a page to administrators. It answers 404 to everyone else so that the page does
// not advertise itself. It is adminPage under the name the routes use.
func (s *Frontend) admin(h func(http.ResponseWriter, *http.Request, models.User)) http.HandlerFunc {
	return s.adminPage(h)
}

// adminPage is the frontend guard of the Admin pages. An administrator with two-step verification
// on is sent to /admin/verify for a code first; the backend decides (GET /admin/step-up) and
// enforces the same on every admin endpoint (internalAdmin), so this redirect is a convenience.
func (s *Frontend) adminPage(h func(http.ResponseWriter, *http.Request, models.User)) http.HandlerFunc {
	return s.adminBasic(func(w http.ResponseWriter, r *http.Request, u models.User) {
		need, err := s.api.AdminStepUp(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		if need {
			http.Redirect(w, r, "/admin/verify", http.StatusSeeOther)
			return
		}
		h(w, r, u)
	})
}

// adminBasic is admin without the second step: for the page that asks for it.
func (s *Frontend) adminBasic(h func(http.ResponseWriter, *http.Request, models.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		if u == nil {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if !u.IsAdmin() {
			http.NotFound(w, r)
			return
		}
		h(w, r, *u)
	}
}

// adminRedirect leads back to the Admin page at to, which shows msg.
func adminRedirect(w http.ResponseWriter, r *http.Request, to, msg string) {
	if len(msg) > maxFlashLen {
		msg = msg[:maxFlashLen]
	}
	http.Redirect(w, r, to+"?"+apiclient.FlashQuery(msg), http.StatusSeeOther)
}

// adminDone answers a change: it shows the backend's message on the Admin page at to. A change of
// the settings this process acts on (base URL, proxies, TLS) is fetched first, so it applies before
// the redirect.
func (s *Frontend) adminDone(w http.ResponseWriter, r *http.Request, to string, res apiclient.AdminResult, err error) {
	if err != nil {
		s.fail(w, err)
		return
	}
	s.afterAdminChange(r, res)
	adminRedirect(w, r, to, res.Message)
}

func (s *Frontend) afterAdminChange(r *http.Request, res apiclient.AdminResult) {
	if !res.ConfigChanged {
		return
	}
	if err := s.RefreshConfig(r.Context()); err != nil {
		log.Warn().Err(err).Msg("could not fetch the new settings from the backend; the poll will retry")
	}
}

// adminHome is the overview. The providers were edited on /admin before the pages were split, so an
// old ?edit= link leads on to the sign-in page.
func (s *Frontend) adminHome(w http.ResponseWriter, r *http.Request, u models.User) {
	if r.URL.Query().Has("edit") {
		http.Redirect(w, r, adminSignInPath+"?"+r.URL.RawQuery, http.StatusMovedPermanently)
		return
	}
	s.renderAdmin(w, r, u, "", nil)
}

// renderAdmin shows the Admin page of section (the overview has none); link is a reset link that is
// shown once.
func (s *Frontend) renderAdmin(w http.ResponseWriter, r *http.Request, u models.User, section string, link *resetLinkView) {
	edit := ""
	if section == "sign-in" {
		edit = r.URL.Query().Get("edit")
	}
	page, err := s.api.AdminPage(r.Context(), edit)
	if err != nil {
		s.fail(w, err)
		return
	}
	view := &adminView{AdminPage: page, Version: s.Version, GoVersion: runtime.Version(), ResetLink: link,
		TLS: tlsView{TLSView: page.TLS, ListenError: s.listenError()}}
	if view.Version == "" {
		view.Version = "dev"
	}
	s.render(w, "admin.html", http.StatusOK, pageData{Title: "Admin · DexaFix", Tab: "admin", Section: section, User: &u, Msg: flashParam(r), Admin: view})
}

// targetID reads the user id of the path; it answers 404 when it is not a number.
func targetID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return 0, false
	}
	return id, true
}

func (s *Frontend) adminAddUser(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminAddUser(r.Context(), r.PostFormValue("username"), r.PostFormValue("email"), r.PostFormValue("password"))
	s.adminDone(w, r, adminUsersPath, res, err)
}

func (s *Frontend) adminSignup(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminSignup(r.Context(), r.PostFormValue("enabled") == "1")
	s.adminDone(w, r, adminSignInPath, res, err)
}

func (s *Frontend) adminSetRole(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := targetID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminSetRole(r.Context(), id, r.PostFormValue("role"))
	s.adminDone(w, r, adminUsersPath, res, err)
}

func (s *Frontend) adminSetStrengthLevel(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := targetID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminSetStrengthLevel(r.Context(), id, r.PostFormValue("enabled") == "1")
	s.adminDone(w, r, adminUsersPath, res, err)
}

func (s *Frontend) adminSetStrengthLevelBulk(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := targetID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminSetStrengthLevelBulk(r.Context(), id, r.PostFormValue("enabled") == "1")
	s.adminDone(w, r, adminUsersPath, res, err)
}

func (s *Frontend) adminSetWithingsAuto(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := targetID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminSetWithingsAuto(r.Context(), id, r.PostFormValue("enabled") == "1")
	s.adminDone(w, r, adminUsersPath, res, err)
}

func (s *Frontend) adminSetStrengthLevelPush(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := targetID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminSetStrengthLevelPush(r.Context(), id, r.PostFormValue("enabled") == "1")
	s.adminDone(w, r, adminUsersPath, res, err)
}

func (s *Frontend) adminSetPassword(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := targetID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminSetPassword(r.Context(), id, r.PostFormValue("password"))
	s.adminDone(w, r, adminUsersPath, res, err)
}

func (s *Frontend) adminDeleteUser(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := targetID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminDeleteUser(r.Context(), id)
	s.adminDone(w, r, adminUsersPath, res, err)
}

func (s *Frontend) adminMakeReviewUser(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := targetID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminMakeReviewUser(r.Context(), id)
	s.adminDone(w, r, adminUsersPath, res, err)
}

func (s *Frontend) adminRefreshReviewData(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := targetID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminRefreshReviewData(r.Context(), id, r.PostFormValue("username"))
	s.adminDone(w, r, adminUsersPath, res, err)
}

func (s *Frontend) adminStopReviewUser(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := targetID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminStopReviewUser(r.Context(), id, r.PostFormValue("username"))
	s.adminDone(w, r, adminUsersPath, res, err)
}

func (s *Frontend) adminPasswordLogin(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminPasswordLogin(r.Context(), r.PostFormValue("enabled") == "1")
	s.adminDone(w, r, adminSignInPath, res, err)
}

func (s *Frontend) adminSaveProvider(w http.ResponseWriter, r *http.Request, _ models.User) {
	f := r.PostFormValue
	res, err := s.api.AdminSaveProvider(r.Context(), apiclient.ProviderForm{
		Slug: f("slug"), Label: f("label"), Kind: f("kind"), Issuer: f("issuer"),
		AuthURL: f("auth_url"), TokenURL: f("token_url"), UserinfoURL: f("userinfo_url"),
		ClientID: f("client_id"), ClientSecret: f("client_secret"),
		AppleTeamID: f("apple_team_id"), AppleKeyID: f("apple_key_id"),
		Scopes: f("scopes"), SubjectClaim: f("subject_claim"), NameClaim: f("name_claim"),
		AllowSignup: f("allow_signup") != "",
	})
	s.adminDone(w, r, adminSignInPath, res, err)
}

func (s *Frontend) adminDeleteProvider(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminDeleteProvider(r.Context(), r.PathValue("slug"))
	s.adminDone(w, r, adminSignInPath, res, err)
}

func (s *Frontend) adminSaveWithings(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminSaveWithings(r.Context(), apiclient.WithingsForm{
		ClientID: r.PostFormValue("client_id"), RedirectURL: r.PostFormValue("redirect_url"),
		ClientSecret: r.PostFormValue("client_secret"), ClearSecret: r.PostFormValue("clear_secret") != "",
	})
	s.adminDone(w, r, adminIntegrationsPath, res, err)
}

// adminResetLink makes a one-time reset link and shows it on the Users page.
func (s *Frontend) adminResetLink(w http.ResponseWriter, r *http.Request, admin models.User) {
	id, ok := targetID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminResetLink(r.Context(), id, r.PostFormValue("email") != "")
	if err != nil {
		s.fail(w, err)
		return
	}
	if res.ResetLink == nil {
		adminRedirect(w, r, adminUsersPath, res.Message)
		return
	}
	s.renderAdmin(w, r, admin, "users", res.ResetLink)
}
