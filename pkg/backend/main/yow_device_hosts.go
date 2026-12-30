package mainbackend

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

// An administrator may set one host name per device model (e.g. WBS13 -> wbs13.example.com). The
// YOW gateway answers the default host (yow_host) and each of these. They must differ from each
// other, from the default YOW host, from its public origin and from the Sleep mat's host.
const (
	deviceHostConflict = "Device host names must be different from each other, from the default YOW host and from the Sleep mat host."
	deviceHostFormat   = "Enter a device host DNS name of at most 48 ASCII characters, without a scheme, port or path."
	deviceHostModelMsg = "Choose a device model that can have a host name."
)

// decodeDeviceHosts reads the stored device_hosts setting: a JSON object of model -> host.
func decodeDeviceHosts(raw string) (map[string]string, error) {
	out := map[string]string{}
	if raw == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	for m, h := range out {
		if strings.TrimSpace(h) == "" {
			delete(out, m)
		}
	}
	return out, nil
}

// deviceHostsSetting reads the stored device host names; a value that no longer parses is ignored
// with a warning, like the other stored settings.
func (s *Backend) deviceHostsSetting(ctx context.Context) (map[string]string, error) {
	raw, err := s.settingValue(ctx, settingDeviceHosts)
	if err != nil {
		return nil, err
	}
	hosts, err := decodeDeviceHosts(raw)
	if err != nil {
		log.Warn().Err(err).Msg("ignoring the stored device hosts")
		return map[string]string{}, nil
	}
	return hosts, nil
}

// sameName compares two host names, case-insensitively; an empty name matches nothing.
func sameName(a, b string) bool {
	return a != "" && b != "" && strings.EqualFold(a, b)
}

// hostClashes reports whether host is one of the device host names.
func hostClashes(host string, deviceHosts map[string]string) bool {
	for _, h := range deviceHosts {
		if sameName(h, host) {
			return true
		}
	}
	return false
}

// originClashes reports whether the host name of a public origin is one of the device host names.
func originClashes(origin string, deviceHosts map[string]string) bool {
	u, err := url.Parse(strings.TrimSpace(origin))
	return err == nil && hostClashes(u.Hostname(), deviceHosts)
}

// originIsHost reports whether the host name of a public origin equals host.
func originIsHost(origin, host string) bool {
	u, err := url.Parse(strings.TrimSpace(origin))
	return err == nil && sameName(u.Hostname(), host)
}

// certNamesHost reports whether a certificate's names cover host: an exact name (case-insensitive)
// or a wildcard such as *.example.com for one leading label. Informational only.
func certNamesHost(names []string, host string) bool {
	for _, n := range names {
		if strings.EqualFold(n, host) {
			return true
		}
		if suffix, ok := strings.CutPrefix(n, "*."); ok {
			if _, domain, found := strings.Cut(host, "."); found && strings.EqualFold(domain, suffix) {
				return true
			}
		}
	}
	return false
}

func (s *Backend) internalAdminSaveDeviceHosts(w http.ResponseWriter, r *http.Request, _ models.User) {
	if s.yow == nil {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	var in apiclient.DeviceHostsForm
	if !internalDecode(w, r, &in) {
		return
	}
	ctx := r.Context()
	models := devicemodel.HostModels()
	known := make(map[string]bool, len(models))
	for _, m := range models {
		known[m] = true
	}
	out, seen := map[string]string{}, map[string]bool{}
	for _, e := range in.Hosts {
		m := strings.TrimSpace(e.Model)
		if !known[m] {
			adminMsg(w, deviceHostModelMsg)
			return
		}
		host := strings.ToLower(strings.TrimSpace(e.Host))
		if host == "" {
			continue // an empty entry clears that model's host
		}
		if len(host) > 48 || !matDNSName.MatchString(host) || net.ParseIP(host) != nil {
			adminMsg(w, deviceHostFormat)
			return
		}
		if seen[host] {
			adminMsg(w, deviceHostConflict)
			return
		}
		seen[host] = true
		out[m] = host
	}
	mat, err := s.settingValue(ctx, settingWSM02Host)
	if err != nil {
		internalError(w, err)
		return
	}
	yowHost, err := s.settingValue(ctx, settingYowHost)
	if err != nil {
		internalError(w, err)
		return
	}
	origin, err := s.settingValue(ctx, settingYowOrigin)
	if err != nil {
		internalError(w, err)
		return
	}
	yowName, _, _ := strings.Cut(strings.TrimSpace(yowHost), ":")
	for _, host := range out {
		if sameName(strings.TrimSpace(mat), host) || sameName(yowName, host) || originIsHost(origin, host) {
			adminMsg(w, deviceHostConflict)
			return
		}
	}
	value := ""
	if len(out) > 0 {
		value = string(must.Value(json.Marshal(out))) // a map of strings always marshals
	}
	if err := s.putOrClear(ctx, settingDeviceHosts, value); err != nil {
		internalError(w, err)
		return
	}
	if err := s.reloadSettings(ctx); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditSettingChanged, "device-hosts")
	adminMsg(w, "Device host names saved. The gateway picks them up within 30 seconds.")
}
