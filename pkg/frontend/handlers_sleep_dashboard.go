package frontend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

type sleepMatCard struct {
	Label, State, Since, NightURL string
	Current                       bool
	LastNight                     *sleepNightView
}

type sleepBedCard struct {
	Mats         []sleepMatCard
	Anyone, Both string
}

func sleepNightURL(user, at int64, ref string) string {
	path := userPath(user, fmt.Sprintf("sleep/night/%d", at))
	if ref != "" {
		path += "?" + (url.Values{"mat": {ref}}).Encode()
	}
	return path
}

func sleepNightDownloadURL(user, at int64, ref string) string {
	path := sleepNightURL(user, at, ref)
	if ref != "" {
		return path + "&download=1"
	}
	return path + "?download=1"
}

func downloadSleepNight(w http.ResponseWriter, n apiclient.SleepNightDetail) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="sleep-night-%d.json"`, n.Start.Unix()))
	_ = json.NewEncoder(w).Encode(n)
}

func sleepOccupancyText(v *bool) string {
	if v == nil {
		return "Unknown"
	}
	if *v {
		return "Yes"
	}
	return "No"
}

func sleepMatCardOf(m apiclient.SleepMatSummary, u models.User) sleepMatCard {
	card := sleepMatCard{Label: m.Label, Current: m.Current, State: sleepStateText(m.State)}
	if card.State == "" {
		card.State = "Unknown"
		if !m.Current {
			card.State = "Not shared"
		}
	}
	if m.Since != nil {
		card.Since = whenIn(*m.Since, u)
	}
	if n := m.LastNight; n != nil {
		ref := n.DeviceRef
		if ref == "" {
			ref = m.DeviceRef
		}
		card.NightURL = sleepNightURL(u.ID, n.Start.Unix(), ref)
		// Reuse the gap-aware charts without constructing the detailed minute table and raw lists.
		card.LastNight = &sleepNightView{
			When: whenIn(n.Start, u), Until: whenIn(n.End, u), Asleep: sleepDurationText(n.AsleepMinutes),
			InBed: sleepDurationText(n.InBedMinutes), Unknown: sleepDurationText(n.UnknownMinutes),
			SleepScore: sleepScoreViewOf(n.SleepScore), RecoveryScore: sleepScoreViewOf(n.RecoveryScore),
			Hypnogram: buildSleepHypnogram(n.Minutes, n.Start, n.End, u.Location()),
			Charts:    buildSleepCharts(n.Minutes, n.Start, n.End, u.Location()),
		}
	}
	return card
}

func buildSleepDashboard(ov apiclient.SleepOverview, u models.User) ([]sleepMatCard, []sleepBedCard) {
	var mats []sleepMatCard
	for _, m := range ov.Mats {
		mats = append(mats, sleepMatCardOf(m, u))
	}
	var beds []sleepBedCard
	for _, bed := range ov.Beds {
		card := sleepBedCard{Anyone: sleepOccupancyText(bed.Anyone), Both: sleepOccupancyText(bed.Both)}
		for _, mat := range bed.Mats {
			card.Mats = append(card.Mats, sleepMatCardOf(mat, u))
		}
		beds = append(beds, card)
	}
	return mats, beds
}

type sleepIndToggle struct {
	Key, Label string
	Selected   string
}
type sleepIndView struct {
	Locale   string
	Switches []sleepIndToggle
}

func sleepIndChoice(v *bool) string {
	if v == nil {
		return ""
	}
	if *v {
		return "on"
	}
	return "off"
}

func buildSleepIndView(in apiclient.SleepIndSettings) sleepIndView {
	return sleepIndView{Locale: in.Locale, Switches: []sleepIndToggle{
		{"mm", "Mute microphone", sleepIndChoice(in.MuteMic)}, {"ps", "Presence sensing", sleepIndChoice(in.Presence)},
		{"apnea", "Apnea eligibility", sleepIndChoice(in.Apnea)}, {"highfreqsync", "High-frequency sync", sleepIndChoice(in.HighFreqSync)},
	}}
}

func parseSleepIndForm(r *http.Request) (apiclient.SleepIndSettings, string) {
	in := apiclient.SleepIndSettings{Locale: strings.TrimSpace(r.PostFormValue("lg"))}
	for key, target := range map[string]**bool{"mm": &in.MuteMic, "ps": &in.Presence, "apnea": &in.Apnea, "highfreqsync": &in.HighFreqSync} {
		switch r.PostFormValue(key) {
		case "":
		case "on":
			*target = new(true)
		case "off":
			*target = new(false)
		default:
			return in, "Choose On, Off or Device default for each setting."
		}
	}
	return in, ""
}

func (s *Frontend) adminSleepSettings(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := pathNumber(w, r, "id")
	if !ok {
		return
	}
	in, msg := parseSleepIndForm(r)
	if msg != "" {
		http.Error(w, msg, http.StatusBadRequest)
		return
	}
	res, err := s.api.AdminSleepSettings(r.Context(), id, in)
	s.adminSaid(w, r, adminMatPath(id), res.Message, err)
}
