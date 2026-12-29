package mainbackend

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

const (
	settingWSM02Enabled = "wsm02_enabled"
	settingWSM02Host    = "wsm02_host"
	matHostConflict     = "The Sleep mat and the scales need different host names."
)

type wsm02Settings = matapi.Config

func (s *Backend) wsm02Config(ctx context.Context) (matapi.Config, error) {
	enabled, err := s.settingValue(ctx, settingWSM02Enabled)
	if err != nil {
		return matapi.Config{}, err
	}
	host, err := s.settingValue(ctx, settingWSM02Host)
	return matapi.Config{Enabled: enabled == valueEnabled && host != "", Host: host}, err
}

var matDNSName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*$`)

func matHostClashes(mat, scale, origin string) bool {
	name, _, _ := strings.Cut(strings.TrimSpace(scale), ":")
	u, err := url.Parse(strings.TrimSpace(origin))
	return mat != "" && (strings.EqualFold(name, mat) || (err == nil && strings.EqualFold(u.Hostname(), mat)))
}

// Check the reserved name before the scale handler writes any of the scale settings.
func (s *Backend) saveScaleSettings(w http.ResponseWriter, r *http.Request, u models.User) {
	host, err := s.settingValue(r.Context(), settingWSM02Host)
	if err != nil {
		internalError(w, err)
		return
	}
	if host != "" {
		var raw bytes.Buffer
		r.Body = io.NopCloser(io.TeeReader(r.Body, &raw))
		var in apiclient.YOWForm
		if !internalDecode(w, r, &in) {
			return
		}
		if matHostClashes(host, in.Host, in.PublicOrigin) {
			adminMsg(w, matHostConflict)
			return
		}
		r.Body = io.NopCloser(&raw)
	}
	s.internalAdminSaveYow(w, r, u)
}

func (s *Backend) internalAdminSaveWSM02(w http.ResponseWriter, r *http.Request, _ models.User) {
	if s.yow == nil {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	var in apiclient.WSM02Settings
	if !internalDecode(w, r, &in) {
		return
	}
	ctx := r.Context()
	host := strings.TrimSpace(in.Host)
	if host != "" || in.Enabled {
		if len(host) > 48 || !matDNSName.MatchString(host) || net.ParseIP(host) != nil {
			adminMsg(w, "Enter a WSM02 DNS name of at most 48 ASCII characters, without a scheme, port or path.")
			return
		}
		y, err := s.loadYowSettings(ctx)
		if err != nil {
			internalError(w, err)
			return
		}
		if matHostClashes(host, y.host, y.origin) {
			adminMsg(w, matHostConflict)
			return
		}
	}
	liveTarget := ""
	if raw := strings.TrimSpace(in.LiveTarget); raw != "" {
		ip, port, err := matlive.ParseLiveTarget(raw)
		if err != nil {
			adminMsg(w, "Enter the live stream target as an IPv4 address with an optional UDP port, such as 203.0.113.9:8446 (empty turns it off).")
			return
		}
		liveTarget = must.Value(matlive.LiveTarget(ip, port)) // ParseLiveTarget checked what LiveTarget needs
	}
	if host != "" || in.Enabled {
		if err := s.store.PutSetting(ctx, settingWSM02Host, strings.ToLower(host)); err != nil {
			internalError(w, err)
			return
		}
	}
	enabled := valueDisabled
	if in.Enabled {
		enabled = valueEnabled
	}
	if err := s.store.PutSetting(ctx, settingWSM02Enabled, enabled); err != nil {
		internalError(w, err)
		return
	}
	if err := s.store.PutSetting(ctx, settingWSM02LiveTarget, liveTarget); err != nil {
		internalError(w, err)
		return
	}
	if err := s.reloadSettings(ctx); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditSettingChanged, "wsm02")
	adminMsg(w, "Sleep mat settings saved. The gateway picks them up within 30 seconds.")
}
