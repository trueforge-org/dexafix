package frontend

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"
	"unicode"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// What others share with the person (Friends), and the page of the link of a share. The backend
// answers with what is shared only; these pages show nothing else and change nothing but the share
// itself.

const notSharedAnyMore = "This is no longer shared with you."

type friendsView struct {
	Unverified      bool
	Pending, Active []friendRow
}

type friendRow struct {
	ID                             int64
	Owner, Metrics, Until, Expires string
}

type friendView struct {
	ID           int64
	Owner, Base  string
	Since, Until string
	Down         bool
	Ranges       []chartOption
	Tiles        []tileView
	Charts       []chartCard
	Columns      []field
	Days         []friendDay
	ScanFields   []field
	Scans        []row
	Sections     []friendSection
	ShowECGs     bool
	ECGs         []ecgView
	HeartDay     *chartView
	ShowHeartDay bool
	ShowNights   bool
	Nights       []sleepNightRow
	// ECG is the page of one recording.
	ECG *ecgView
}

// Empty says that there is nothing to show in the range.
func (v *friendView) Empty() bool {
	return len(v.Tiles)+len(v.Charts)+len(v.Days)+len(v.Scans)+len(v.Sections) == 0 && !v.ShowECGs && !v.ShowHeartDay && !v.ShowNights
}

type friendDay struct {
	Date  string
	Cells []estCell
}

type friendSection struct {
	Title  string
	Charts []chartCard
	Fields []field
	Rows   []row
}

type inviteView struct {
	Mode                       string // "invite", "declined" or "invalid"
	Owner, Email, Metrics      string
	Token                      string
	SignedIn, Match, CanSignUp bool
	Friends                    string
}

func (s *Frontend) friendRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /u/{id}/friends", s.user(func(w http.ResponseWriter, r *http.Request, u models.User) {
		s.friendsPage(w, r, u, "", http.StatusOK)
	}))
	mux.HandleFunc("GET /u/{id}/friends/{share}", s.user(s.friendPage))
	mux.HandleFunc("GET /u/{id}/friends/{share}/ecg/{ecg}", s.user(s.friendECGPage))
	mux.HandleFunc("POST /u/{id}/friends/{share}/answer", s.user(s.friendAnswer))
	mux.HandleFunc("POST /u/{id}/friends/{share}/remove", s.user(s.friendRemove))
	mux.HandleFunc("GET /share", s.shareInvitePage)
	mux.HandleFunc("POST /share/decline", s.shareInviteDecline)
}

func (s *Frontend) friendsPage(w http.ResponseWriter, r *http.Request, u models.User, errMsg string, status int) {
	p, err := s.api.Friends(r.Context(), u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	toRow := func(x apiclient.ReceivedShare) friendRow {
		row := friendRow{ID: x.ID, Owner: x.Owner, Metrics: metricLabels(x.Metrics), Expires: whenIn(x.ExpiresAt, u)}
		if x.EndsAt != nil {
			row.Until = lastDay(*x.EndsAt, u.Location())
		}
		return row
	}
	v := &friendsView{Unverified: p.Unverified}
	for _, x := range p.Pending {
		v.Pending = append(v.Pending, toRow(x))
	}
	for _, x := range p.Active {
		v.Active = append(v.Active, toRow(x))
	}
	s.render(w, "friends.html", status, pageData{
		Title: u.DisplayName() + " · Friends", Tab: "friends", User: &u, Error: errMsg, Msg: flashParam(r), Friends: v,
	})
}

// friendError answers a failed call about one share: one that is gone leads back to Friends.
func (s *Frontend) friendError(w http.ResponseWriter, r *http.Request, u models.User, err error) {
	if apiclient.StatusOf(err) == http.StatusNotFound {
		savedRedirect(w, r, userPath(u.ID, "friends"), notSharedAnyMore)
		return
	}
	s.fail(w, err)
}

func (s *Frontend) friendAnswer(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := pathNumber(w, r, "share")
	if !ok {
		return
	}
	answer := r.PostFormValue("answer")
	err := s.api.AnswerShare(r.Context(), u.ID, id, answer)
	switch {
	case err == nil:
		msg := "Declined."
		if answer == apiclient.ShareAccept {
			msg = "Accepted."
		}
		savedRedirect(w, r, userPath(u.ID, "friends"), msg)
	case apiclient.IsCode(err, apiclient.CodeInvalid) || apiclient.IsCode(err, apiclient.CodeForbidden):
		s.friendsPage(w, r, u, err.Error(), http.StatusUnprocessableEntity)
	default:
		s.friendError(w, r, u, err)
	}
}

func (s *Frontend) friendRemove(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := pathNumber(w, r, "share")
	if !ok {
		return
	}
	if err := s.api.LeaveShare(r.Context(), u.ID, id); err != nil {
		s.friendError(w, r, u, err)
		return
	}
	savedRedirect(w, r, userPath(u.ID, "friends"), "Removed.")
}

func friendBase(userID, shareID int64) string {
	return userPath(userID, "friends") + "/" + strconv.FormatInt(shareID, 10)
}

// newFriendView is the head of the pages of one share, with the owner's time zone.
func newFriendView(u models.User, id int64, d apiclient.FriendData) (*friendView, *time.Location) {
	loc := models.User{Timezone: d.Timezone}.Location()
	v := &friendView{ID: id, Owner: d.Share.Owner, Base: friendBase(u.ID, id), Down: d.Down}
	if d.Share.Since != nil {
		v.Since = d.Share.Since.UTC().Format(dateLayout)
	}
	if d.Share.EndsAt != nil {
		v.Until = lastDay(*d.Share.EndsAt, loc)
	}
	return v, loc
}

func (s *Frontend) renderFriend(w http.ResponseWriter, u models.User, v *friendView, loc *time.Location) {
	s.render(w, "friend.html", http.StatusOK, pageData{
		Title: v.Owner + " · shared with you", Tab: "friends", User: &u, Timezone: loc.String(), Friend: v,
	})
}

func (s *Frontend) friendPage(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := pathNumber(w, r, "share")
	if !ok {
		return
	}
	rng := selectedRange(r.URL.Query().Get("range"))
	d, err := s.api.Friend(r.Context(), u.ID, id, pageDays(rng))
	if err != nil {
		s.friendError(w, r, u, err)
		return
	}
	v, loc := newFriendView(u, id, d)
	v.Ranges = rangeOptions(v.Base, rng)
	friendBody(v, d, u, rng)
	friendHealth(v, d, loc, rng)
	s.renderFriend(w, u, v, loc)
}

// friendBody fills in the tiles, the charts, the table of days and the scans.
func friendBody(v *friendView, d apiclient.FriendData, u models.User, rng chartRange) {
	w := weightUnit(u)
	show := uncertaintyView{Chart: !u.HideSDChart, Tiles: !u.HideSDTiles, Weight: w}
	res := estimate.Result{Days: d.Days}
	if ov := buildOverviewWith(res, u.ID, []string{}, rng.Key, show); ov != nil {
		v.Tiles = ov.Tiles
	}
	days := daysIn(d.Days, w)
	window := daysInRange(days, rng.Days)
	var shown []estimate.Field
	for _, f := range estimateFields(w) {
		pts := fieldSeries(days, f.Key, rng.Days)
		if len(pts) >= 2 {
			p := plot{field: f, points: pts, class: "s0", band: show.Chart, text: textFor(f.Key, w)}
			c, _ := buildChart([]plot{p}, rng.Desc) // one kind of values: no warning
			v.Charts = append(v.Charts, chartCard{Title: f.Label, Chart: c})
		}
		if slices.ContainsFunc(window, func(day estimate.DayEstimate) bool { _, ok := day.Values[f.Key]; return ok }) {
			shown = append(shown, f)
			v.Columns = append(v.Columns, field{f.Key, f.Label, f.Unit})
		}
	}
	if len(shown) > 0 {
		for _, day := range window {
			line := friendDay{Date: day.Date.Format(dateLayout)}
			for _, f := range shown {
				cell := estCell{Text: "–"}
				if x, ok := day.Values[f.Key]; ok {
					cell.Text = cellText(f.Key, w).write(x.V)
					if isFilled(x) {
						cell.Class = "filled"
					}
				}
				line.Cells = append(line.Cells, cell)
			}
			v.Days = append(v.Days, line)
		}
	}
	friendScans(v, d.Scans, u)
}

// friendScanValues are the values of a scan in the order of friendScanFields.
func friendScanValues(x *apiclient.FriendScan) []**float64 {
	return []**float64{&x.WeightKg, &x.FatRatioPct, &x.FatMassKg, &x.FatFreeMassKg, &x.LeanMassKg, &x.BoneMassKg,
		&x.VisceralFatMassKg, &x.BMDGCm2, &x.TScore, &x.ZScore, &x.AndroidFatPct, &x.GynoidFatPct}
}

// friendScanFields are the fields of a DEXA scan that are shared.
var friendScanFields = dexaFields[:12]

func friendScans(v *friendView, scans []apiclient.FriendScan, u models.User) {
	var used []int
	for i := range friendScanFields {
		if slices.ContainsFunc(scans, func(x apiclient.FriendScan) bool { return *friendScanValues(&x)[i] != nil }) {
			used = append(used, i)
		}
	}
	fields := make([]field, len(used))
	for j, i := range used {
		fields[j] = friendScanFields[i]
	}
	v.ScanFields = fieldsIn(fields, weightUnit(u))
	for _, x := range scans {
		all := friendScanValues(&x)
		targets := make([]**float64, len(used))
		for j, i := range used {
			targets[j] = all[i]
		}
		// The date of a scan is a calendar date, so it is not moved to a time zone.
		v.Scans = append(v.Scans, row{When: x.Date.Format(dateLayout), Cells: cells(fields, targets, weightUnit(u))})
	}
}

// friendHealth fills in the sections, the ECG recordings, the heart rate through a day and the nights.
func friendHealth(v *friendView, d apiclient.FriendData, loc *time.Location, rng chartRange) {
	shared := func(key string) bool { return slices.Contains(d.Share.Metrics, key) }
	daily := dailyMeans(d.Points, loc)
	for _, page := range sectionsPages {
		for _, sec := range page.sections {
			if !shared(sec.name) || len(sec.columns) == 0 {
				continue
			}
			list := d.Sections[sec.name]
			x := friendSection{Title: sec.title, Charts: chartsFor(sec.name, daily, rng)}
			for _, c := range sec.columns {
				if slices.ContainsFunc(list, func(m apiclient.FriendMeasurement) bool { _, ok := m.Values[c.Key]; return ok }) {
					x.Fields = append(x.Fields, c)
				}
			}
			if len(x.Fields) > 0 {
				for _, m := range list {
					line := row{When: m.At.In(loc).Format("2006-01-02 15:04")}
					for _, c := range x.Fields {
						cell := "–"
						if value, ok := m.Values[c.Key]; ok {
							cell = models.AfibLabel(c.Key, value)
						}
						line.Cells = append(line.Cells, cell)
					}
					x.Rows = append(x.Rows, line)
				}
			}
			v.Sections = append(v.Sections, x)
		}
	}
	if v.ShowECGs = shared(models.ShareECG); v.ShowECGs {
		for _, x := range d.ECGs {
			v.ECGs = append(v.ECGs, friendECGView(v.Base, x, loc, false))
		}
	}
	if v.ShowHeartDay = shared(models.ShareDailyHeart); v.ShowHeartDay && len(d.HeartDay) > 0 {
		day := time.Unix(d.HeartDay[0].T, 0).In(loc).Format(dateLayout)
		v.HeartDay = buildDayChart(&models.Series{Points: d.HeartDay}, loc, day)
	}
	if v.ShowNights = shared(models.ShareSleepNights); v.ShowNights {
		for _, n := range d.Nights {
			// The backend may be asked for more days than the range, for the tiles.
			if rng.Days > 0 && n.Start.Before(d.Nights[0].Start.AddDate(0, 0, -rng.Days)) {
				continue
			}
			v.Nights = append(v.Nights, sleepNightRow{
				When: n.Start.In(loc).Format("2006-01-02 15:04"), KindLabel: sleepKindText(n.Kind),
				Asleep: sleepDurationText(n.AsleepMinutes), InBed: sleepDurationText(n.InBedMinutes), Awake: sleepDurationText(n.AwakeMinutes),
				Stages:     fmt.Sprintf("Light %s · Deep %s · REM %s", sleepDurationText(n.LightMinutes), sleepDurationText(n.DeepMinutes), sleepDurationText(n.REMMinutes)),
				SleepScore: sleepScoreText(n.SleepScore), RecoveryScore: sleepScoreText(n.RecoveryScore),
			})
		}
	}
}

// friendECGView is a shared recording; its links stay on the share's pages.
func friendECGView(base string, x apiclient.FriendECG, loc *time.Location, withTrace bool) ecgView {
	v := newECGView(0, models.Series{ID: x.ID, MeasuredAt: x.At, N: x.N, SamplingHz: x.SamplingHz, Values: x.Values, Samples: x.Samples}, loc, withTrace)
	v.Path, v.DeletePath = base+"/ecg/"+strconv.FormatInt(x.ID, 10), ""
	return v
}

func (s *Frontend) friendECGPage(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := pathNumber(w, r, "share")
	if !ok {
		return
	}
	ecg, ok := pathNumber(w, r, "ecg")
	if !ok {
		return
	}
	x, err := s.api.FriendECG(r.Context(), u.ID, id, ecg)
	if err != nil {
		s.friendError(w, r, u, err)
		return
	}
	// The recording names neither its owner nor their time zone: the share does.
	d, err := s.api.Friend(r.Context(), u.ID, id, 1)
	if err != nil {
		s.friendError(w, r, u, err)
		return
	}
	v, loc := newFriendView(u, id, d)
	e := friendECGView(v.Base, x, loc, true)
	v.ECG = &e
	s.renderFriend(w, u, v, loc)
}

// ---- the link of a share ----

// shareToken says whether t can be the token of a link: it travels in a header.
func shareToken(t string) bool {
	if t == "" || len(t) > 256 {
		return false
	}
	for _, c := range t {
		if c > unicode.MaxASCII || !unicode.IsGraphic(c) || c == ' ' {
			return false
		}
	}
	return true
}

func (s *Frontend) renderInvite(w http.ResponseWriter, v inviteView, status int) {
	w.Header().Set("Referrer-Policy", "no-referrer") // the link carries the secret in its query
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, "share_invite.html", status, pageData{Title: "Shared health data · DexaFix", Invite: &v})
}

// inviteError answers a failed call about a link; an unknown, answered or old one has its own page.
func (s *Frontend) inviteError(w http.ResponseWriter, err error) {
	if apiclient.StatusOf(err) == http.StatusNotFound {
		s.renderInvite(w, inviteView{Mode: "invalid"}, http.StatusNotFound)
		return
	}
	s.fail(w, err)
}

func (s *Frontend) shareInvitePage(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("t")
	if !shareToken(token) {
		s.renderInvite(w, inviteView{Mode: "invalid"}, http.StatusNotFound)
		return
	}
	i, err := s.api.ShareInvite(r.Context(), token)
	if err != nil {
		s.inviteError(w, err)
		return
	}
	v := inviteView{Mode: "invite", Owner: i.Owner, Email: i.Email, Metrics: metricLabels(i.Metrics), Token: token,
		SignedIn: i.SignedIn, Match: i.Match, CanSignUp: i.CanSignUp}
	if i.Match {
		v.Friends = userPath(i.UserID, "friends")
	}
	s.renderInvite(w, v, http.StatusOK)
}

func (s *Frontend) shareInviteDecline(w http.ResponseWriter, r *http.Request) {
	token := r.PostFormValue("t")
	if !shareToken(token) {
		s.renderInvite(w, inviteView{Mode: "invalid"}, http.StatusNotFound)
		return
	}
	if err := s.api.DeclineShareLink(r.Context(), token); err != nil {
		s.inviteError(w, err)
		return
	}
	s.renderInvite(w, inviteView{Mode: "declined"}, http.StatusOK)
}
