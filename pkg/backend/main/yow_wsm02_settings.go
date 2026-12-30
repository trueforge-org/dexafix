package mainbackend

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	matoa "github.com/trueforge-org/dexafix/pkg/withings/wsm02/ota"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

const (
	settingWSM02Enabled  = "wsm02_enabled"
	settingWSM02Host     = "wsm02_host"
	settingWSM02Offer    = "wsm02_offer_updates"
	settingWSM02Origin   = "wsm02_public_origin"
	settingWSM02Versions = "wsm02_update_versions"
	matHostConflict      = "The Sleep mat and the scales need different host names."
	matOriginMsg         = "The public origin is an address like https://wsm02.example.com, with no path."
	matOriginHostMsg     = "The public origin must use the same host name as the WSM02 host."
)

type wsm02Settings struct {
	matapi.Config
	// OfferUpdates is the wsm02_offer_updates setting: offer firmware updates in session replies.
	OfferUpdates bool
	// PublicOrigin is the wsm02_public_origin setting, normalised; empty uses https://<host>.
	PublicOrigin string
	// Versions are the pinned patched builds selected in wsm02_update_versions.
	Versions []int
}

func (s *Backend) wsm02Config(ctx context.Context) (wsm02Settings, error) {
	get := func(name string) (string, error) { return s.settingValue(ctx, name) }
	enabled, err := get(settingWSM02Enabled)
	if err != nil {
		return wsm02Settings{}, err
	}
	host, err := get(settingWSM02Host)
	if err != nil {
		return wsm02Settings{}, err
	}
	offer, err := get(settingWSM02Offer)
	if err != nil {
		return wsm02Settings{}, err
	}
	origin, err := get(settingWSM02Origin)
	if err != nil {
		return wsm02Settings{}, err
	}
	versions, err := get(settingWSM02Versions)
	if err != nil {
		return wsm02Settings{}, err
	}
	return wsm02Settings{
		Config:       matapi.Config{Enabled: enabled == valueEnabled && host != "", Host: host},
		OfferUpdates: offer == valueEnabled,
		PublicOrigin: origin,
		Versions:     parseWsm02Versions(versions),
	}, nil
}

// parseWsm02Versions reads the comma-separated build numbers of wsm02_update_versions. Invalid
// entries are ignored; the offer reads the pinned builds again, so an unknown number is never
// offered.
func parseWsm02Versions(raw string) []int {
	seen := map[int]bool{}
	out := []int{}
	for _, part := range strings.Split(raw, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n <= 0 || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}

func formatWsm02Versions(vs []int) string {
	seen := map[int]bool{}
	out := []int{}
	for _, n := range vs {
		if n > 0 && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Ints(out)
	parts := make([]string, len(out))
	for i, n := range out {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ",")
}

// wsm02PinnedBuilds are the pinned patched builds of the Sleep mat, from the same profile pins
// that the firmware store verifies against.
func wsm02PinnedBuilds() []yowprofile.SleepBuild {
	pin, ok := sleepPin(matoa.Model)
	if !ok {
		return nil
	}
	return pin.Builds
}

func wsm02VersionViews(cfg wsm02Settings) []apiclient.WSM02UpdateVersion {
	selected := map[int]bool{}
	for _, v := range cfg.Versions {
		selected[v] = true
	}
	var out []apiclient.WSM02UpdateVersion
	for _, b := range wsm02PinnedBuilds() {
		out = append(out, apiclient.WSM02UpdateVersion{Version: b.Version, Target: b.Target, Enabled: selected[b.Version]})
	}
	return out
}

// offerOrigin is the URL prefix for a staged image: the configured public origin, or https://
// followed by the mat host when no origin was set. Empty when the site is not configured.
func (c wsm02Settings) offerOrigin() string {
	if c.PublicOrigin != "" {
		return c.PublicOrigin
	}
	if c.Host == "" {
		return ""
	}
	return "https://" + c.Host
}

var matDNSName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*$`)

func matHostClashes(mat, scale, origin string, deviceHosts map[string]string) bool {
	if mat == "" {
		return false
	}
	name, _, _ := strings.Cut(strings.TrimSpace(scale), ":")
	u, err := url.Parse(strings.TrimSpace(origin))
	return strings.EqualFold(name, mat) || (err == nil && strings.EqualFold(u.Hostname(), mat)) || hostClashes(mat, deviceHosts)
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
		devices, derr := s.deviceHostsSetting(r.Context())
		if derr != nil {
			internalError(w, derr)
			return
		}
		if matHostClashes(host, in.Host, in.PublicOrigin, devices) {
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
		if matHostClashes(host, y.host, y.origin, y.deviceHosts) {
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
	origin := strings.TrimSpace(in.PublicOrigin)
	if origin != "" {
		o, ok := validYowOrigin(origin)
		if !ok {
			adminMsg(w, matOriginMsg)
			return
		}
		u, _ := url.Parse(o) // validYowOrigin parsed it already
		if host != "" && !strings.EqualFold(u.Hostname(), host) {
			adminMsg(w, matOriginHostMsg)
			return
		}
		origin = u.Scheme + "://" + strings.ToLower(u.Host)
	}
	pinned := map[int]bool{}
	for _, b := range wsm02PinnedBuilds() {
		pinned[b.Version] = true
	}
	var selectedVersions []int
	for _, v := range in.Versions {
		if !v.Enabled {
			continue
		}
		if !pinned[v.Version] {
			adminMsg(w, "Choose only pinned patched WSM02 builds.")
			return
		}
		selectedVersions = append(selectedVersions, v.Version)
	}
	if host != "" || in.Enabled {
		if err := s.store.PutSetting(ctx, settingWSM02Host, strings.ToLower(host)); err != nil {
			internalError(w, err)
			return
		}
	}
	enabled, offer := valueDisabled, valueDisabled
	if in.Enabled {
		enabled = valueEnabled
	}
	if in.OfferUpdates {
		offer = valueEnabled
	}
	if err := s.store.PutSetting(ctx, settingWSM02Enabled, enabled); err != nil {
		internalError(w, err)
		return
	}
	if err := s.store.PutSetting(ctx, settingWSM02LiveTarget, liveTarget); err != nil {
		internalError(w, err)
		return
	}
	if err := s.store.PutSetting(ctx, settingWSM02Offer, offer); err != nil {
		internalError(w, err)
		return
	}
	if err := s.putOrClear(ctx, settingWSM02Origin, origin); err != nil {
		internalError(w, err)
		return
	}
	if err := s.putOrClear(ctx, settingWSM02Versions, formatWsm02Versions(selectedVersions)); err != nil {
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
