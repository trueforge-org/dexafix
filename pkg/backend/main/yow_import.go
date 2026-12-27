package mainbackend

// The import of a YourOwnWeigh backup (POST .../households/{hid}/import). It is a mount file of the
// two trees (design section 16.3). Only an owner imports, only into the active members of the
// household, profiles among them, with a recent code from someone with two-step verification.
// Scales and their secrets are not imported; a person's body type is, onto the member's slots.

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	scalebackend "github.com/trueforge-org/dexafix/pkg/withings/backend"
	yowbackup "github.com/trueforge-org/dexafix/pkg/yow/backup"
)

const (
	auditHouseholdImport = "household.import"

	importBusyMsg    = "Other imports are running. Try again in a minute."
	importNoneMsg    = "Choose at least one person to import."
	importMemberMsg  = "Choose an active member of the household for each person, or skip them."
	importTwiceMsg   = "Choose each member only once."
	importUnknownMsg = "That person is not in the backup. Choose the file again."
)

// importSlots bounds the imports that are read at once: each holds a file in memory.
var importSlots = make(chan struct{}, 2)

func init() { auditLabels[auditHouseholdImport] = "YourOwnWeigh backup imported" }

func (s *Backend) internalImportRoutes(mux *http.ServeMux, households string) {
	mux.HandleFunc("POST "+households+"/{hid}/import/preview", s.internalUser(s.internalImportPreview))
	mux.HandleFunc("POST "+households+"/{hid}/import", s.internalUser(s.internalYOWImport))
}

func importSlot(w http.ResponseWriter) (release func(), ok bool) {
	select {
	case importSlots <- struct{}{}:
		return func() { <-importSlots }, true
	default:
		internalFail(w, http.StatusTooManyRequests, apiclient.CodeThrottled, importBusyMsg)
		return nil, false
	}
}

// importTargets are the users of a household that readings can be imported into: its active members,
// which include its guest and child profiles.
func (s *Backend) importTargets(ctx context.Context, householdID int64) (map[int64]models.User, error) {
	members, err := s.activeHouseholdMembers(ctx, householdID)
	if err != nil {
		return nil, err
	}
	out := map[int64]models.User{}
	for id := range members {
		u, err := s.store.GetUser(ctx, id)
		if err != nil {
			return nil, err
		}
		out[id] = u
	}
	return out, nil
}

// importedByPerson maps the readings of a backup, by the person YOW gave them to. A group that
// appears twice is taken once.
func importedByPerson(e yowbackup.Export, now time.Time) (groups map[int64][]scalebackend.Imported, left map[int64]int, nobody int) {
	scales := map[int64]*yowbackup.Scale{}
	for i := range e.Scales {
		scales[e.Scales[i].ID] = &e.Scales[i]
	}
	groups, left = map[int64][]scalebackend.Imported{}, map[int64]int{}
	seen := map[string]int{}
	for _, r := range e.Readings {
		if r.UserID == nil {
			nobody++
			continue
		}
		var scale *yowbackup.Scale
		if r.ScaleID != nil {
			scale = scales[*r.ScaleID]
		}
		g, ok := scalebackend.ImportGroup(r, scale, now)
		if !ok {
			left[*r.UserID]++
			continue
		}
		key := strconv.FormatInt(*r.UserID, 10) + " " + g.Measurement.ExternalID
		if i, dup := seen[key]; dup {
			groups[*r.UserID][i] = g
			continue
		}
		seen[key] = len(groups[*r.UserID])
		groups[*r.UserID] = append(groups[*r.UserID], g)
	}
	return groups, left, nobody
}

func (s *Backend) internalImportPreview(w http.ResponseWriter, r *http.Request, u models.User) {
	h, ok := s.ownerHousehold(w, r, u)
	if !ok || !s.recentCode(w, r, u) {
		return
	}
	release, ok := importSlot(w)
	if !ok {
		return
	}
	defer release()
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, apiclient.MaxImportFile+1))
	if err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "The file is larger than 10 MiB.")
		return
	}
	e, err := yowbackup.Parse(data)
	if err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, err.Error())
		return
	}
	targets, err := s.importTargets(r.Context(), h.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	groups, left, nobody := importedByPerson(e, time.Now())
	out := apiclient.ImportPreview{Data: e.Encode(), Nobody: nobody, People: []apiclient.ImportPerson{}, Targets: []apiclient.ImportTarget{}}
	for _, p := range e.Users {
		x := apiclient.ImportPerson{ID: p.ID, Name: p.Name, ShortName: p.ShortName, Left: left[p.ID]}
		for _, g := range groups[p.ID] {
			if g.Reading != nil {
				x.Weighins++
			} else {
				x.Others++
			}
			at := g.Measurement.MeasuredAt
			if x.From == nil || at.Before(*x.From) {
				x.From = &at
			}
			if x.To == nil || at.After(*x.To) {
				x.To = &at
			}
		}
		out.People = append(out.People, x)
	}
	for _, id := range slices.Sorted(maps.Keys(targets)) {
		out.Targets = append(out.Targets, apiclient.ImportTarget{UserID: id, Name: userDisplayName(targets[id])})
	}
	slices.SortStableFunc(out.Targets, func(a, b apiclient.ImportTarget) int { return strings.Compare(a.Name, b.Name) })
	internalJSON(w, http.StatusOK, out)
}

func (s *Backend) internalYOWImport(w http.ResponseWriter, r *http.Request, u models.User) {
	h, ok := s.ownerHousehold(w, r, u)
	if !ok {
		return
	}
	release, ok := importSlot(w)
	if !ok {
		return
	}
	defer release()
	var in apiclient.ImportConfirm
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, apiclient.MaxImportForm)).Decode(&in); err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid request")
		return
	}
	if !s.recentCode(w, r, u) {
		return
	}
	e, err := yowbackup.Decode(in.Data)
	if err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, err.Error())
		return
	}
	ctx := r.Context()
	targets, err := s.importTargets(ctx, h.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	// Everything is checked before anything is written.
	people := map[int64]bool{}
	for _, p := range e.Users {
		people[p.ID] = true
	}
	taken := map[int64]bool{}
	for person, to := range in.People {
		_, member := targets[to]
		switch {
		case !people[person]:
			deviceRefused(w, importUnknownMsg)
			return
		case !member:
			deviceRefused(w, importMemberMsg)
			return
		case taken[to]:
			deviceRefused(w, importTwiceMsg)
			return
		}
		taken[to] = true
	}
	if len(in.People) == 0 {
		deviceRefused(w, importNoneMsg)
		return
	}
	groups, _, _ := importedByPerson(e, time.Now())
	var parts []string
	for _, person := range slices.Sorted(maps.Keys(in.People)) {
		to := targets[in.People[person]]
		res, err := s.importInto(ctx, to, groups[person])
		if err != nil {
			internalError(w, err) // what was stored stays; importing again adds nothing twice
			return
		}
		name := userDisplayName(to)
		text := name + ": " + strconv.Itoa(res.Imported) + " new, " + strconv.Itoa(res.Unchanged) + " already there"
		if res.Skipped > 0 {
			text += ", " + strconv.Itoa(res.Skipped) + " days left out because they have readings from elsewhere"
		}
		// Recorded as soon as the readings are stored: a later failure must not hide them.
		s.audit(r, to.ID, auditHouseholdImport, householdDetail(h.ID))
		if to.ID != u.ID && res.Imported+res.MeasurementsImported > 0 {
			s.notifyHousehold(ctx, to.ID, h.ID, auditHouseholdImport, userDisplayName(u)+" imported readings from a YourOwnWeigh backup into your account.")
		}
		if i := slices.IndexFunc(e.Users, func(p yowbackup.User) bool { return p.ID == person }); e.Users[i].BodyType != "" {
			kind := string(e.Users[i].BodyType)
			scales, err := s.importBodyType(r, h.ID, to, kind)
			if err != nil {
				internalError(w, err)
				return
			}
			if scales > 0 {
				text += ", body type " + kind + " set on " + strconv.Itoa(scales) + " scale(s)"
			}
		}
		parts = append(parts, text)
	}
	deviceDone(w, "Imported. "+strings.Join(parts, "; ")+".")
}

// importBodyType puts the body type of the backup on the person's slots of the household's scales
// that have the choice and none made yet: a choice made here stays. It returns how many it set.
func (s *Backend) importBodyType(r *http.Request, householdID int64, u models.User, bodyType string) (int, error) {
	ctx := r.Context()
	devices, err := s.store.ListHouseholdDevices(ctx, householdID)
	if err != nil {
		return 0, err
	}
	set := 0
	for _, d := range devices {
		can, err := s.devices.BodyTypes(ctx, d.ID)
		if err != nil {
			return set, err
		}
		if !can {
			continue
		}
		slots, err := s.devices.Slots(ctx, d.ID)
		if err != nil {
			return set, err
		}
		sl, ok := slots[u.ID]
		if !ok || sl.BodyType != "" {
			continue
		}
		sl.BodyType = bodyType
		refusal, err := s.devices.SetSlot(ctx, d.ID, u, sl)
		if err != nil || refusal != "" {
			return set, err
		}
		s.audit(r, u.ID, auditDeviceSlot, deviceDetail(d.ID))
		set++
	}
	return set, nil
}

// importInto stores one person's readings as an import of the source yow. It only adds: a stored
// reading is never changed (another household may share the member, and the external ids are the same
// for everyone who has the file), and a day with readings from elsewhere keeps them.
func (s *Backend) importInto(ctx context.Context, u models.User, groups []scalebackend.Imported) (bodyapi.ImportResult, error) {
	if len(groups) == 0 {
		return bodyapi.ImportResult{}, nil
	}
	req := bodyapi.ReconcileRequest{Source: models.SourceYOW, InsertOnly: true}
	for _, g := range groups {
		if g.Reading != nil {
			req.Fetched = append(req.Fetched, *g.Reading)
		}
		req.Measurements = append(req.Measurements, g.Measurement)
	}
	return s.body.Reconcile(ctx, u, req)
}
