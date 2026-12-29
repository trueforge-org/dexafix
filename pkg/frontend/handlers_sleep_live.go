package frontend

import (
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// The Sleep mat live view: an experimental page with the state of the live stream, and the
// WebSocket that is proxied to the backend while the page is open. The backend decides who may
// watch which mat and filters the frames to the person's own mats.

const sleepLiveSocketPath = "/sleep/live-socket"

type sleepLiveView struct {
	Available  bool
	Enabled    bool
	Configured bool
	Mats       []string
	SocketPath string
}

func (s *Frontend) sleepLiveRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /u/{id}/sleep/live", s.user(s.sleepLivePage))
}

func (s *Frontend) sleepLivePage(w http.ResponseWriter, r *http.Request, u models.User) {
	page, err := s.api.SleepLivePage(r.Context(), u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	v := &sleepLiveView{
		Available: page.Available, Enabled: page.Enabled, Configured: page.Configured,
		Mats: page.Mats, SocketPath: sleepLiveSocketPath,
	}
	s.render(w, "sleep_live.html", http.StatusOK, pageData{
		Title: u.DisplayName() + " · sleep live", Tab: "sleep", User: &u, Timezone: u.Location().String(), SleepLive: v,
	})
}

// sleepLiveSocket is the chain of the live view socket. The backend decides who may open it and
// checks the right again while it is open.
func (s *Frontend) sleepLiveSocket() http.Handler {
	return s.socketChain(s.signedIn(func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		s.api.SleepLiveSocket(s.socketHandler, u.ID).ServeHTTP(w, r)
	}))
}
