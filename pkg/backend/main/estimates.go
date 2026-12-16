package mainbackend

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// withingsView reports the Withings state for a user. Unlike oauthProvider it also returns a view
// when the server lacks credentials, so the pages can say so instead of showing nothing.
func (s *Backend) withingsView(r *http.Request, u models.User) *integrationView {
	p, ok := s.providerNamed(providerWithings)
	if !ok || p.OAuth == nil {
		return nil
	}
	configured, _ := p.OAuth.Configured(r.Context(), s)
	v := &integrationView{Configured: configured, AutoAllowed: u.WithingsAutoAllowed, AutoOn: u.WithingsAutoAllowed && u.WithingsAuto,
		VerboseAllowed: u.WithingsVerboseAllowed, VerboseOn: u.WithingsVerboseAllowed && u.WithingsVerbose}
	v.Connected = configured && s.connected(r.Context(), p, u.ID)
	if v.Connected {
		v.AutoPaused = s.pausedReason(r.Context(), u.ID, kindWithingsImport)
		v.NeedsReconnect = s.withingsLacksActivity(r.Context(), u.ID)
	}
	return v
}

// withingsLacksActivity reports whether the stored connection is known to lack the activity
// permission. A connection whose scope is not known yet (made before the scope was kept) is not
// said to lack it: the next import learns the scope.
func (s *Backend) withingsLacksActivity(ctx context.Context, userID int64) bool {
	data, err := s.store.GetIntegration(ctx, userID, providerWithings)
	if err != nil {
		return false
	}
	var t struct {
		Scope string `json:"scope"`
	}
	if json.Unmarshal(data, &t) != nil || t.Scope == "" {
		return false
	}
	for _, sc := range strings.FieldsFunc(t.Scope, func(r rune) bool { return r == ',' || r == ' ' }) {
		if sc == "user.activity" {
			return false
		}
	}
	return true
}
