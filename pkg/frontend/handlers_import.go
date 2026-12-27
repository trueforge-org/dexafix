package frontend

import (
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

const (
	maxFlashLen = 300
)

// flashRedirect goes back to the estimates page with a message.
func flashRedirect(w http.ResponseWriter, r *http.Request, userID int64, msg string) {
	pageRedirect(w, r, userID, "estimates", msg)
}

// addRedirect goes to the Add data page with a message.
func addRedirect(w http.ResponseWriter, r *http.Request, userID int64, msg string) {
	pageRedirect(w, r, userID, "add", msg)
}

func pageRedirect(w http.ResponseWriter, r *http.Request, userID int64, page, msg string) {
	if len(msg) > maxFlashLen {
		msg = msg[:maxFlashLen]
	}
	http.Redirect(w, r, userPath(userID, page)+"?"+apiclient.FlashQuery(msg), http.StatusSeeOther)
}

// integrationPageRoutes registers the pages of imports and the OAuth flow. Everything is per user.
func (s *Frontend) integrationPageRoutes(mux *http.ServeMux) {
	// POST /u/{id}/import/{provider} with an optional day form value (a row of the daily table), or
	// all=1 for the whole history (Add data). back=body, sent by the estimates page, returns there;
	// it is a fixed word, never an address taken from the request.
	mux.HandleFunc("POST /u/{id}/import/{provider}", s.user(func(w http.ResponseWriter, r *http.Request, u models.User) {
		var f apiclient.Flash
		var err error
		if r.PostFormValue("all") == "1" {
			f, err = s.api.ImportAll(r.Context(), u.ID, r.PathValue("provider"))
		} else {
			f, err = s.api.Import(r.Context(), u.ID, r.PathValue("provider"), r.PostFormValue("day"))
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		if r.PostFormValue("back") == "body" {
			flashRedirect(w, r, u.ID, f.Message)
			return
		}
		addRedirect(w, r, u.ID, f.Message)
	}))

	// OAuth: connect sends the user to the provider; the provider returns to the fixed callback URL.
	// The backend keeps the state in a cookie, which the frontend only relays.
	mux.HandleFunc("GET /u/{id}/integrations/{provider}/connect", s.user(func(w http.ResponseWriter, r *http.Request, u models.User) {
		target, err := s.api.ConnectIntegration(r.Context(), u.ID, r.PathValue("provider"))
		if err != nil {
			s.fail(w, err)
			return
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
	}))

	mux.HandleFunc("GET /integrations/{provider}/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		f, err := s.api.IntegrationCallback(r.Context(), r.PathValue("provider"), q.Get("state"), q.Get("code"), q.Get("error"))
		if err != nil {
			s.fail(w, err)
			return
		}
		addRedirect(w, r, f.UserID, f.Message)
	})

	mux.HandleFunc("POST /u/{id}/integrations/{provider}/disconnect", s.user(func(w http.ResponseWriter, r *http.Request, u models.User) {
		f, err := s.api.DisconnectIntegration(r.Context(), u.ID, r.PathValue("provider"))
		if err != nil {
			s.fail(w, err)
			return
		}
		addRedirect(w, r, u.ID, f.Message)
	}))
}
