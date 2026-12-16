package frontend

import (
	"net/http"
	"sort"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// The parts of the Heart page that are not sections: the ECG recordings with their trace page, and
// the heart rate through a day.

func (s *Frontend) heartRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /u/{id}/heart/ecg/{item}", s.user(s.ecgPage))
	mux.HandleFunc("POST /u/{id}/heart/ecg/{item}/delete", s.user(s.ecgDelete))
}

func (s *Frontend) ecgPage(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := itemID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	x, err := s.api.ECG(r.Context(), u.ID, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	v := newECGView(u.ID, x, u.Location(), true)
	s.render(w, "ecg.html", http.StatusOK, pageData{
		Title: u.DisplayName() + " · ECG " + v.When, Tab: "heart", User: &u, ECG: &v, Timezone: u.Location().String(),
	})
}

func (s *Frontend) ecgDelete(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := itemID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if err := s.api.DeleteECG(r.Context(), u.ID, id); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, userPath(u.ID, "heart")+"#ecg-recordings", http.StatusSeeOther)
}

// heartExtras are what the Heart page shows besides its sections.
type heartExtras struct {
	ECGs     []ecgView
	ECGPager *pager
	Day      *heartDayView
}

// loadHeartExtras fetches the ECG recordings (one page, from the cursor in ecg-before) and the heart
// rate of the day in the query (the newest day with data by default).
func (s *Frontend) loadHeartExtras(r *http.Request, u models.User, rangeKey string) (heartExtras, error) {
	var e heartExtras
	before := r.URL.Query().Get("ecg-before")
	page, err := s.api.ECGPage(r.Context(), u.ID, before)
	if err != nil {
		return e, err
	}
	for _, x := range page.Series {
		e.ECGs = append(e.ECGs, newECGView(u.ID, x, u.Location(), false))
	}
	e.ECGPager = &pager{Paged: before != "", Next: page.Next}
	day, err := s.api.HeartDayPage(r.Context(), u.ID, r.URL.Query().Get("day"))
	if err != nil {
		return e, err
	}
	v := &heartDayView{Day: day.Day, HasDays: len(day.Days) > 0, RangeKey: rangeKey}
	if v.HasDays {
		v.First, v.Last = day.Days[0], day.Days[len(day.Days)-1]
		i := sort.SearchStrings(day.Days, day.Day) // the first day not before the one shown
		if i > 0 {
			v.Prev = day.Days[i-1]
		}
		j := i
		if j < len(day.Days) && day.Days[j] == day.Day {
			j++
		}
		if j < len(day.Days) {
			v.Next = day.Days[j]
		}
	}
	v.Chart = buildDayChart(day.Series, u.Location(), day.Day)
	e.Day = v
	return e, nil
}
