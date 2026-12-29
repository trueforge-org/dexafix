package mainbackend

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	scalebackend "github.com/trueforge-org/dexafix/pkg/withings/backend"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matoa "github.com/trueforge-org/dexafix/pkg/withings/wsm02/ota"
	p "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// sleepOTA is the backend's authority for firmware updates over Wi-Fi for the Sleep mats. It stages
// the pinned patched build when the setting is on, the verified image is stored and the bed is
// empty, turns the authority's decisions into syp.blc/syp.sha1 offers and 2555 nudges, and serves
// the image bytes for the gateway's /fw route. The stages and the build that stopped being offered
// live in this process; a restart offers once more.
type sleepOTA struct {
	s        *Backend
	svc      *matoa.Service
	bed      func(int64) bool
	mu       sync.Mutex
	settled  map[int64]map[int]bool // device id -> builds no longer offered after expiry or exhaustion
	origin   string
	offerOn  bool
	versions string
}

func newSleepOTA(s *Backend, bed func(int64) bool, now func() time.Time) *sleepOTA {
	return &sleepOTA{
		s: s, bed: bed, settled: map[int64]map[int]bool{},
		svc: matoa.New(matoa.Options{BedEmpty: bed, Now: now}),
	}
}

// configure applies new Sleep mat settings. Turning updates off or changing the origin drops the
// staged updates and the settled builds; an unchanged reload keeps them.
func (o *sleepOTA) configure(cfg wsm02Settings) {
	origin := cfg.offerOrigin()
	scheme, host := "https", ""
	if u, err := url.Parse(origin); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		scheme, host = u.Scheme, u.Host
	}
	selected := wsm02SelectedBuilds(cfg)
	offerOn := cfg.Enabled && cfg.OfferUpdates && host != "" && len(selected) > 0
	versions := formatWsm02Versions(cfg.Versions)
	o.mu.Lock()
	changed := offerOn != o.offerOn || origin != o.origin || versions != o.versions
	o.offerOn, o.origin, o.versions = offerOn, origin, versions
	if changed {
		o.settled = map[int64]map[int]bool{}
	}
	o.mu.Unlock()
	o.svc.SetOrigin(scheme, host)
	if changed {
		o.svc.ClearAll()
	}
}

func (o *sleepOTA) isSettled(deviceID int64, build int) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.settled[deviceID][build]
}

func (o *sleepOTA) settle(deviceID int64, build int) {
	if build <= 0 {
		return
	}
	o.mu.Lock()
	if o.settled[deviceID] == nil {
		o.settled[deviceID] = map[int]bool{}
	}
	o.settled[deviceID][build] = true
	o.mu.Unlock()
}

func (o *sleepOTA) clearSettled(deviceID int64) {
	o.mu.Lock()
	delete(o.settled, deviceID)
	o.mu.Unlock()
}

func (o *sleepOTA) clearDevice(deviceID int64) {
	o.svc.Clear(deviceID)
	o.clearSettled(deviceID)
}

// wsm02SelectedBuilds returns the selected pinned builds in offering order: the target build
// first when it is selected, then the others newest first. A version that is not in the pins is
// never returned.
func wsm02SelectedBuilds(cfg wsm02Settings) []yowprofile.SleepBuild {
	selected := map[int]bool{}
	for _, v := range cfg.Versions {
		selected[v] = true
	}
	var target *yowprofile.SleepBuild
	var rest []yowprofile.SleepBuild
	for _, b := range wsm02PinnedBuilds() {
		if !selected[b.Version] {
			continue
		}
		if b.Target {
			bb := b
			target = &bb
			continue
		}
		rest = append(rest, b)
	}
	sort.Slice(rest, func(i, j int) bool { return rest[i].Version > rest[j].Version })
	var out []yowprofile.SleepBuild
	if target != nil {
		out = append(out, *target)
	}
	return append(out, rest...)
}

// loadImage reads the pinned build from the firmware store. The authority checks every field and
// the SHA-256 again; this only keeps a different stored image from passing as the target.
func (o *sleepOTA) loadImage(ctx context.Context, target yowprofile.SleepBuild) (matoa.Image, bool) {
	f, err := o.s.yow.stores.Firmware(ctx, target.SHA256)
	if err != nil {
		log.Debug().Err(err).Str("model", matoa.Model).Int("build", target.Version).Msg("Sleep mat firmware image is not stored")
		return matoa.Image{}, false
	}
	if f.Version != target.Version || f.Model != matoa.Model || len(f.Data) != target.Size {
		log.Warn().Str("model", matoa.Model).Int("build", f.Version).Msg("stored Sleep mat firmware does not match the pinned target")
		return matoa.Image{}, false
	}
	return matoa.Image{Model: f.Model, Build: f.Version, Kind: f.Kind, Verified: f.Verified, SHA256: f.SHA256, Data: f.Data}, true
}

// noUpdate says whether the mat already runs the target or a newer patched build, which the mat's
// protocol does not downgrade.
func noUpdate(current, target int) bool {
	return current == target || current >= 100 && current <= 999 && current > target
}

// offer decides on a successful login whether the session reply carries an update offer. It stages
// only a selected pinned build whose verified image is stored, only to a mat on an older build and
// only while the bed is empty, and keeps the authority's offer limit of three for one stage. A
// failed transfer or a bootloader rollback is offered again while offers remain; after expiry or
// the last offer the build is not staged again in this process.
func (o *sleepOTA) offer(ctx context.Context, deviceID int64, currentBuild int) *p.SessionOffer {
	cfg := o.s.cfg().wsm02
	if !cfg.Enabled || !cfg.OfferUpdates {
		return nil
	}
	res := o.svc.Session(deviceID, currentBuild)
	if res.Outcome == matoa.OutcomeNone {
		selected := wsm02SelectedBuilds(cfg)
		if len(selected) == 0 {
			return nil
		}
		if noUpdate(currentBuild, selected[0].Version) {
			o.clearSettled(deviceID)
			return nil
		}
		if o.bed == nil || !o.bed(deviceID) {
			return nil
		}
		for _, target := range selected {
			if noUpdate(currentBuild, target.Version) || o.isSettled(deviceID, target.Version) {
				continue
			}
			img, ok := o.loadImage(ctx, target)
			if !ok {
				continue
			}
			if _, err := o.svc.Stage(deviceID, img); err != nil {
				log.Debug().Err(err).Int64("device", deviceID).Msg("could not stage a Sleep mat firmware update")
				return nil
			}
			res = o.svc.Session(deviceID, currentBuild)
			break
		}
	}
	switch res.Outcome {
	case matoa.OutcomeOffered:
		return &p.SessionOffer{BLC: res.Offer.BLC, SHA1: res.Offer.SHA1}
	case matoa.OutcomeApplied, matoa.OutcomeNoDowngrade:
		o.clearSettled(deviceID)
	case matoa.OutcomeExhausted, matoa.OutcomeExpired:
		o.settle(deviceID, res.Build)
	}
	return nil
}

// nudge reports whether an authenticated mat request must be answered 2555 so the mat logs in
// again and picks up the offer or starts its transfer.
func (o *sleepOTA) nudge(_ context.Context, deviceID int64) bool {
	cfg := o.s.cfg().wsm02
	if !cfg.Enabled || !cfg.OfferUpdates || len(wsm02SelectedBuilds(cfg)) == 0 {
		return false
	}
	return o.svc.Nudge(deviceID) != matoa.NudgeNone
}

func (o *sleepOTA) serve(method, path, rangeHeader string) matoa.Reply {
	return o.svc.Serve(method, path, rangeHeader)
}

const (
	maxMatFirmwareCall = 8 << 10
	// A mat fetches its image in many small range requests; the image route has its own address
	// bucket so a download does not trip the few-requests-per-minute limit of its sync traffic.
	matFirmwareRate  = 1000
	matFirmwareBurst = 2000
)

// wsm02Firmware answers the gateway's call for a firmware image. It runs behind the yow secret
// door and checks the site and the Host again. A refused budget or unknown token is an answer for
// the mat, not an HTTP failure of the link.
func (s *Backend) wsm02Firmware(w http.ResponseWriter, r *http.Request) {
	var in matapi.FirmwareRequest
	if decodeLimited(w, r, maxMatFirmwareCall, &in) != nil {
		internalFail(w, 400, apiclient.CodeInvalid, "invalid firmware request")
		return
	}
	if s.yow == nil || s.yow.mats == nil || s.yow.mats.ota == nil {
		internalFail(w, 404, apiclient.CodeNotFound, "not found")
		return
	}
	m := s.yow.mats
	if !m.fwRate.Allow(scalebackend.AddrKey(in.ClientAddr)) {
		internalJSON(w, 200, matapi.FirmwareResponse{Status: 503, Header: map[string]string{
			"Connection": "keep-alive", "Content-Length": "0", "Retry-After": matoa.RetryAfter,
		}})
		return
	}
	ctx := r.Context()
	release, ok := s.publicGate().Acquire(ctx)
	if !ok {
		internalFail(w, 503, apiclient.CodeUnavailable, "service unavailable")
		return
	}
	defer release()
	cfg, err := s.wsm02Config(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	if !cfg.Enabled || !cfg.OfferUpdates || cfg.Host == "" ||
		!strings.EqualFold(matHost(cfg.Host), matHost(in.Host)) ||
		strings.EqualFold(matHost(cfg.Host), matHost(s.cfg().yow.host)) {
		internalFail(w, 404, apiclient.CodeNotFound, "not found")
		return
	}
	reply := m.ota.serve(in.Method, in.Path, in.Range)
	internalJSON(w, 200, matapi.FirmwareResponse{Status: reply.Status, Header: reply.Header, Body: reply.Body})
}
