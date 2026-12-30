package frontend

import (
	"fmt"
	"net/http"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// Home is the page after sign-in: what waits for the person, the body composition and the newest
// health values. It decides nothing about them: no advice and no judgement. Only the estimates are
// the body of the page; every other call is an extra, which is left out when it fails.

const (
	// homeRange is the window of the chart on Home.
	homeRange = "90"
	// sleepCardPage is the page the Sleep card opens.
	sleepCardPage = "sleep"
)

// homeLink is a button or link of Home.
type homeLink struct{ Label, Href string }

// homeTodo is one thing that waits for the person.
type homeTodo struct {
	Text   string
	Button homeLink
}

// homeStep is one of the steps of a new user; Links are offered until it is done.
type homeStep struct {
	Label string
	Done  bool
	Links []homeLink
}

// homeValue is one value of a card, with its age. Href is set when it has a page of its own.
type homeValue struct{ Label, Value, Href, Age string }

// homeCard is one of the Heart, Sleep and Wellbeing cards.
type homeCard struct {
	Title, Href string
	Rows        []homeValue
}

type homeView struct {
	Greeting, Name, Today string
	Todo                  []homeTodo
	// Steps is empty once all three are done, and when it could not be found out.
	Steps []homeStep
	// NoScan: the person is known to have no DEXA scan. Averaged: their readings are averaged.
	NoScan, Averaged bool
	// Down is set when the estimates could not be had.
	Down     bool
	Body     *overviewView // nil without data
	BodyAge  string        // how old the newest reading or scan is
	Cards    []homeCard
	NoHealth bool // there is no card, and nothing failed that could have filled one
}

func (s *Frontend) homePage(w http.ResponseWriter, r *http.Request, u models.User) {
	ctx := r.Context()
	now := time.Now().In(u.Location())
	v := &homeView{Name: u.DisplayName(), Today: now.Format("2 Jan 2006"), Greeting: "Good to see you", Averaged: !u.WeightSmoothingOff}

	var withings *integrationView
	pg, err := s.api.EstimatesPage(ctx, u.ID, pageDays(selectedRange(homeRange)))
	if err != nil {
		log.Warn().Err(err).Msg("home: could not get the estimates")
		v.Down = true
	} else {
		withings = pg.Withings
		v.Body = homeBody(pg.Result, u)
		v.BodyAge = measuredAge(pg.Result.Days, now)
	}

	if a, err := s.api.Attention(ctx, u.ID); err != nil {
		log.Warn().Err(err).Msg("home: could not count what needs attention")
	} else {
		v.Todo = waitingTodo(u.ID, a)
	}
	v.Todo = append(v.Todo, withingsTodo(u.ID, withings)...)

	readings, readingsErr := s.api.ScalePage(ctx, u.ID, "")
	if readingsErr != nil {
		log.Warn().Err(readingsErr).Msg("home: could not list the readings")
	}
	scans, scansErr := s.api.DexaScans(ctx, u.ID)
	if scansErr != nil {
		log.Warn().Err(scansErr).Msg("home: could not list the scans")
	}
	if readingsErr == nil && scansErr == nil {
		v.NoScan = len(scans) == 0
		v.Steps = homeSteps(u, len(readings.Readings) > 0, len(scans) > 0, withings)
	}
	if len(v.Steps) > 0 && !v.Down && v.Body == nil {
		v.Greeting = "Welcome"
	}

	healthKnown := true
	points, err := s.api.MeasurementPoints(ctx, u.ID, []string{"blood-pressure", "heart-rate", "sleep-heart-rate", "temperature", "breathing"})
	if err != nil {
		log.Warn().Err(err).Msg("home: could not get the measurements")
		healthKnown = false
	}
	var ecg *ecgView
	if page, err := s.api.ECGPage(ctx, u.ID, ""); err != nil {
		log.Warn().Err(err).Msg("home: could not list the ECG recordings")
		healthKnown = false
	} else if len(page.Series) > 0 { // newest first
		x := newECGView(u.ID, page.Series[0], u.Location(), false)
		ecg = &x
		ecg.When = page.Series[0].MeasuredAt.In(u.Location()).Format(dateLayout) + ", " + ageOf(page.Series[0].MeasuredAt, now)
	}
	v.Cards = homeCards(u.ID, points, ecg, now)
	v.NoHealth = healthKnown && len(v.Cards) == 0

	s.render(w, "home.html", http.StatusOK, pageData{Title: u.DisplayName() + " · home", Tab: "home", User: &u, Msg: flashParam(r), Home: v})
}

// homeBody is the tiles and the chart of the graphs the person chose, nil without data.
func homeBody(res estimate.Result, u models.User) *overviewView {
	ov := buildOverviewWith(res, u.ID, u.ChartFields, homeRange,
		uncertaintyView{Chart: !u.HideSDChart, Tiles: !u.HideSDTiles, Weight: weightUnit(u)})
	// Home has no graph picker, so it does not ask to use one.
	if ov != nil && len(chartSelection(u.ChartFields)) == 0 {
		ov.Note = ""
	}
	return ov
}

// ageOf words how many calendar days before now a moment was, in now's time zone.
func ageOf(t, now time.Time) string {
	date := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	return ageDays(daysBetween(date(t.In(now.Location())), date(now)))
}

func ageDays(n int) string {
	switch {
	case n <= 0:
		return "today"
	case n == 1:
		return "yesterday"
	}
	return fmt.Sprintf("%d days ago", n)
}

// measuredAge says how old the newest day with a weight of its own (a reading or a scan) is; the
// series itself runs up to today. days are newest first; empty without any.
func measuredAge(days []estimate.DayEstimate, now time.Time) string {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for _, d := range days {
		if x, ok := d.Values[weightKey]; ok && (x.Origin == estimate.OriginMeasured || x.Origin == estimate.OriginDexa) {
			return "Last reading or scan: " + ageDays(daysBetween(d.Date, today))
		}
	}
	if len(days) > 0 {
		return "No reading or scan in the last " + homeRange + " days"
	}
	return ""
}

// counted words a number of things.
func counted(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func waitingTodo(userID int64, a apiclient.Attention) []homeTodo {
	var out []homeTodo
	add := func(n int, one, many, path string) {
		if n > 0 {
			out = append(out, homeTodo{counted(n, one, many), homeLink{"Review", userPath(userID, path)}})
		}
	}
	add(a.Shares, "share to answer", "shares to answer", "friends")
	add(a.Invites, "invitation to a household", "invitations to households", "households")
	add(a.WeighIns, "weigh-in to claim", "weigh-ins to claim", "scales#weigh-ins")
	add(a.Notices, "unread notice", "unread notices", "scales#notices")
	return out
}

func withingsTodo(userID int64, w *integrationView) []homeTodo {
	if w == nil {
		return nil
	}
	var out []homeTodo
	fix := homeLink{"Fix", userPath(userID, "add") + "#withings"}
	if w.AutoPaused != "" {
		out = append(out, homeTodo{"Withings imports are paused", fix})
	}
	if w.NeedsReconnect {
		out = append(out, homeTodo{"Withings needs to be reconnected", fix})
	}
	return out
}

// homeSteps are the three steps to a first corrected estimate, nil when all are done. withings is
// nil when it is not known: then only typing is offered.
func homeSteps(u models.User, hasReading, hasScan bool, withings *integrationView) []homeStep {
	height := u.HeightCm != nil
	if height && hasReading && hasScan {
		return nil
	}
	steps := []homeStep{
		{Label: "Enter your height", Done: height},
		{Label: "Add scale readings", Done: hasReading},
		{Label: "Add a DEXA scan", Done: hasScan},
	}
	if !height {
		steps[0].Links = []homeLink{{"Open profile", userPath(u.ID, "settings")}}
	}
	if !hasReading {
		var links []homeLink
		if withings != nil && withings.Configured {
			if withings.Connected {
				links = append(links, homeLink{"Import from Withings", userPath(u.ID, "add") + "#withings"})
			} else {
				links = append(links, homeLink{"Connect Withings", userPath(u.ID, "integrations/withings/connect")})
			}
		}
		links = append(links, homeLink{"Type one in", userPath(u.ID, "add/reading")}, homeLink{"Add a device", addDevicePath(u.ID)})
		if withings != nil && !withings.Configured && u.IsAdmin() {
			links = append(links, homeLink{"Set up Withings", "/admin/integrations#withings"})
		}
		steps[1].Links = links
	}
	if !hasScan {
		steps[2].Links = []homeLink{{"Add scan", userPath(u.ID, "add/dexa")}}
	}
	return steps
}

// homeCards are the cards of the health areas that have something to show. points are oldest first.
func homeCards(userID int64, points []apiclient.ChartPoint, ecg *ecgView, now time.Time) []homeCard {
	newest := make(map[string]apiclient.ChartPoint, len(points))
	for _, p := range points {
		if old, ok := newest[p.Key]; !ok || !p.T.Before(old.T) {
			newest[p.Key] = p
		}
	}
	// row adds the newest value of a key, and says whether there is one.
	row := func(c *homeCard, label, key, format string) bool {
		p, ok := newest[key]
		if ok {
			c.Rows = append(c.Rows, homeValue{Label: label, Value: fmt.Sprintf(format, p.V), Age: ageOf(p.T, now)})
		}
		return ok
	}

	heart := homeCard{Title: "Heart", Href: userPath(userID, "heart")}
	// Blood pressure is the newest systolic value with the diastolic one of the same moment.
	if sys, ok := newest["systolic_bp_mmhg"]; ok {
		for _, p := range points {
			if p.Key == "diastolic_bp_mmhg" && p.T.Equal(sys.T) {
				heart.Rows = append(heart.Rows, homeValue{Label: "Blood pressure", Value: fmt.Sprintf("%.0f/%.0f mmHg", sys.V, p.V), Age: ageOf(sys.T, now)})
				break
			}
		}
	}
	if !row(&heart, "Resting pulse", "sleep_hr_min_bpm", "%.0f bpm") {
		row(&heart, "Pulse", "heart_pulse_bpm", "%.0f bpm")
	}
	if ecg != nil {
		heart.Rows = append(heart.Rows, homeValue{Label: "Last ECG", Value: ecg.Class, Href: ecg.Path, Age: ecg.When})
	}

	sleep := homeCard{Title: "Sleep", Href: userPath(userID, sleepCardPage)}
	row(&sleep, "Breathing rate", "sleep_rr_average", "%.0f br/min")
	row(&sleep, "Heart rate", "sleep_hr_average_bpm", "%.0f bpm")

	wellbeing := homeCard{Title: "Wellbeing", Href: userPath(userID, "wellbeing")}
	if !row(&wellbeing, "Temperature", "body_temperature_c", "%.1f °C") &&
		!row(&wellbeing, "Temperature", "temperature_c", "%.1f °C") {
		row(&wellbeing, "Skin temperature", "skin_temperature_c", "%.1f °C")
	}

	var cards []homeCard
	for _, c := range []homeCard{heart, sleep, wellbeing} {
		if len(c.Rows) > 0 {
			cards = append(cards, c)
		}
	}
	return cards
}
