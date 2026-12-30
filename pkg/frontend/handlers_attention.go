package frontend

import (
	"net/http"
	"strconv"

	"github.com/rs/zerolog/log"
)

// attentionBadge is the number on the avatar, which every signed-in page asks for after it has
// loaded. It is not behind s.user: a redirect would put a whole page inside the badge. Anything that
// goes wrong answers 204, which htmx does not swap in, so the badge is just absent.
func (s *Frontend) attentionBadge(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u == nil || r.PathValue("id") != strconv.FormatInt(u.ID, 10) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	a, err := s.api.Attention(r.Context(), u.ID)
	if err != nil {
		log.Warn().Err(err).Msg("could not count what needs attention")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	n := a.Invites + a.WeighIns + a.Notices + a.Shares
	if n == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = s.tmpl["index.html"].ExecuteTemplate(w, "attention", n) // a write to a visitor who left
}
