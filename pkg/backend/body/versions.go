package bodybackend

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
)

// The versions of the algorithms in a user's Withings measurements, and the firmware they hint at.
// Withings does not tell an ordinary application the firmware of a device, but every value carries
// the version of the algorithm that calculated it, and a firmware update changes several at once.
// Everything here is per device: a version belongs to the device that reported it, and the same
// number on two types of device (the Body Scan and the ScanWatch both report a heart rate algorithm
// 1.6.3.0) does not make them the same thing.

// generationMerge is how close two changes of version may be to count as one update: a firmware
// update shows on the groups of the weigh-in and of the heart rate within minutes of each other, but
// the groups arrive in their own order.
const generationMerge = 72 * time.Hour

type observation struct {
	at       time.Time
	versions map[string]string // algorithm family to version
}

// deviceRun is what the measurements of one device say.
type deviceRun struct {
	model   string
	modelID *int
	obs     []observation
}

// deviceRuns groups the Withings measurements by the device that made them (its hashed id).
// Measurements without a device or without a version are left out.
func deviceRuns(ms []models.Measurement) map[string]*deviceRun {
	runs := map[string]*deviceRun{}
	for _, m := range ms {
		if !models.WithingsFamily(m.Source) || m.Device == nil {
			continue
		}
		v := models.AlgoVersions(m)
		if len(v) == 0 {
			continue
		}
		id := m.Device.ID
		if id == "" {
			id = m.Device.Model // a device without an id is told apart by its model
		}
		r := runs[id]
		if r == nil {
			r = &deviceRun{model: m.Device.Model, modelID: m.Device.ModelID}
			runs[id] = r
		}
		r.obs = append(r.obs, observation{at: m.MeasuredAt, versions: v})
	}
	return runs
}

// spansOf lists each version of each family with the first and last time it was seen.
func spansOf(obs []observation) []models.AlgoSpan {
	type key struct{ family, version string }
	byKey := map[key]*models.AlgoSpan{}
	for _, o := range obs {
		for family, version := range o.versions {
			s := byKey[key{family, version}]
			if s == nil {
				s = &models.AlgoSpan{Family: family, Version: version, First: o.at, Last: o.at}
				byKey[key{family, version}] = s
			}
			if o.at.Before(s.First) {
				s.First = o.at
			}
			if o.at.After(s.Last) {
				s.Last = o.at
			}
			s.Readings++
		}
	}
	out := make([]models.AlgoSpan, 0, len(byKey))
	for _, s := range byKey {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Family != out[j].Family {
			return out[i].Family < out[j].Family
		}
		return out[i].First.Before(out[j].First)
	})
	return out
}

// generationsOf finds the stretches in which every version held still. A family seen for the first
// time joins the current stretch (it is not a change); a version that changes starts a new one,
// unless the stretch began less than generationMerge before: then it is the same update.
func generationsOf(obs []observation) []models.FirmwareGuess {
	sorted := append([]observation(nil), obs...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].at.Before(sorted[j].at) })
	cur := map[string]string{}
	var gens []models.FirmwareGuess
	for _, o := range sorted {
		changed := false
		for family, version := range o.versions {
			if old, ok := cur[family]; ok && old != version {
				changed = true
			}
		}
		for family, version := range o.versions {
			cur[family] = version
		}
		if len(gens) == 0 || (changed && o.at.Sub(gens[len(gens)-1].From) >= generationMerge) {
			gens = append(gens, models.FirmwareGuess{From: o.at})
		}
		g := &gens[len(gens)-1]
		g.To = o.at
		g.Readings++
		g.Versions = make(map[string]string, len(cur))
		for family, version := range cur {
			g.Versions[family] = version
		}
	}
	return gens
}

// versionsOfUser is the versions of each Withings device of one user, the device that reported most
// readings first.
func versionsOfUser(ms []models.Measurement) []models.DeviceVersions {
	runs := deviceRuns(ms)
	ids := make([]string, 0, len(runs))
	for id := range runs {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if a, b := len(runs[ids[i]].obs), len(runs[ids[j]].obs); a != b {
			return a > b
		}
		return ids[i] < ids[j]
	})
	out := make([]models.DeviceVersions, 0, len(ids))
	for _, id := range ids {
		r := runs[id]
		out = append(out, models.DeviceVersions{Model: r.model, ModelID: r.modelID, Spans: spansOf(r.obs), Generations: generationsOf(r.obs)})
	}
	return out
}

// versionsSummary adds up the versions of many users by model of device, never mixing models: the
// firmware of one type of device says nothing about another's.
type versionsSummary struct {
	models map[string]*summaryDevice
}

type summaryDevice struct {
	model   string
	modelID *int
	users   int
	spans   map[string]*models.AlgoSpan
	gens    map[string]*models.FirmwareGuess
}

func newVersionsSummary() *versionsSummary {
	return &versionsSummary{models: map[string]*summaryDevice{}}
}

func widen(first, last *time.Time, f, l time.Time) {
	if f.Before(*first) {
		*first = f
	}
	if l.After(*last) {
		*last = l
	}
}

// add counts one user's devices. A user with two devices of one model counts once for the model.
func (s *versionsSummary) add(devices []models.DeviceVersions) {
	counted := map[string]bool{}
	seenSpan := map[string]bool{}
	seenGen := map[string]bool{}
	for _, d := range devices {
		mk := d.Name()
		sd := s.models[mk]
		if sd == nil {
			sd = &summaryDevice{model: d.Model, modelID: d.ModelID, spans: map[string]*models.AlgoSpan{}, gens: map[string]*models.FirmwareGuess{}}
			s.models[mk] = sd
		}
		if !counted[mk] {
			counted[mk] = true
			sd.users++
		}
		for _, sp := range d.Spans {
			k := sp.Family + "\x00" + sp.Version
			cur := sd.spans[k]
			if cur == nil {
				c := sp
				c.Users = 0
				cur = &c
				sd.spans[k] = cur
				cur.Readings = 0
			} else {
				widen(&cur.First, &cur.Last, sp.First, sp.Last)
			}
			cur.Readings += sp.Readings
			if !seenSpan[mk+"\x00"+k] {
				seenSpan[mk+"\x00"+k] = true
				cur.Users++
			}
		}
		for _, g := range d.Generations {
			k := guessKey(g.Versions)
			cur := sd.gens[k]
			if cur == nil {
				c := g
				c.Users, c.Readings = 0, 0
				cur = &c
				sd.gens[k] = cur
			} else {
				widen(&cur.From, &cur.To, g.From, g.To)
			}
			cur.Readings += g.Readings
			if !seenGen[mk+"\x00"+k] {
				seenGen[mk+"\x00"+k] = true
				cur.Users++
			}
		}
	}
}

// guessKey is a stable text for a set of versions.
func guessKey(v map[string]string) string {
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k + "=" + v[k] + ";")
	}
	return b.String()
}

// result lists the models by name, with their versions oldest first.
func (s *versionsSummary) result() []models.DeviceVersions {
	names := make([]string, 0, len(s.models))
	for n := range s.models {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]models.DeviceVersions, 0, len(names))
	for _, n := range names {
		sd := s.models[n]
		d := models.DeviceVersions{Model: sd.model, ModelID: sd.modelID, Users: sd.users, Spans: []models.AlgoSpan{}, Generations: []models.FirmwareGuess{}}
		for _, sp := range sd.spans {
			d.Spans = append(d.Spans, *sp)
		}
		sort.Slice(d.Spans, func(i, j int) bool {
			if d.Spans[i].Family != d.Spans[j].Family {
				return d.Spans[i].Family < d.Spans[j].Family
			}
			return d.Spans[i].First.Before(d.Spans[j].First)
		})
		for _, g := range sd.gens {
			d.Generations = append(d.Generations, *g)
		}
		sort.Slice(d.Generations, func(i, j int) bool { return d.Generations[i].From.Before(d.Generations[j].From) })
		out = append(out, d)
	}
	return out
}

// ---- handlers ----

func (s *Service) deviceVersionsHandler(w http.ResponseWriter, r *http.Request, c bodyapi.Claims) {
	ms, err := s.store.ListMeasurements(r.Context(), c.Subject)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": versionsOfUser(ms)})
}

// withingsVersionsHandler sums the versions of every user's Withings devices by model of device. It
// is for research by an administrator: it names no user, and it reads every user's measurements
// one user at a time, so it is slow on a large database and takes a slot of its own.
func (s *Service) withingsVersionsHandler(w http.ResponseWriter, r *http.Request, _ bodyapi.Claims) {
	release, ok := acquire(w, r, s.estimateSlots)
	if !ok {
		return
	}
	defer release()
	ids, err := s.store.BodyUserIDs(r.Context())
	if err != nil {
		storeError(w, err)
		return
	}
	sum := newVersionsSummary()
	for _, id := range ids {
		ms, err := s.store.ListMeasurements(r.Context(), id)
		if err != nil {
			storeError(w, err)
			return
		}
		sum.add(versionsOfUser(ms))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": sum.result()})
}
