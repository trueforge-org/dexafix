package frontend

import (
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

type adminLogEntryView struct {
	apiclient.AdminLogEntry
	Time  string
	Label string
}

type adminLogsView struct {
	Entries  []adminLogEntryView
	Sources  []string
	Source   string
	Level    string
	Filtered bool
	Refresh  string
}

func (s *Frontend) adminLogRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/logs", s.admin(s.adminLogsHome))
}

func (s *Frontend) adminLogsHome(w http.ResponseWriter, r *http.Request, u models.User) {
	source := r.URL.Query().Get("source")
	level := r.URL.Query().Get("level")
	page, err := s.api.AdminLogs(r.Context(), source, level)
	if err != nil {
		s.fail(w, err)
		return
	}
	sources := append([]string(nil), page.Sources...)
	if source != "" && !slices.Contains(sources, source) {
		sources = append(sources, source)
	}
	view := &adminLogsView{Entries: make([]adminLogEntryView, 0, len(page.Entries)), Sources: sources, Source: source, Level: level, Filtered: source != "" || level != "", Refresh: "/admin/logs"}
	if view.Filtered {
		q := url.Values{}
		if source != "" {
			q.Set("source", source)
		}
		if level != "" {
			q.Set("level", level)
		}
		view.Refresh += "?" + q.Encode()
	}
	for _, entry := range page.Entries {
		label := entry.Level
		switch entry.Level {
		case "info":
			label = "Info"
		case "warn":
			label = "Warning"
		case "error":
			label = "Error"
		}
		view.Entries = append(view.Entries, adminLogEntryView{AdminLogEntry: entry, Time: entry.Timestamp.UTC().Format(time.RFC3339), Label: label})
	}
	s.render(w, "adminlogs.html", http.StatusOK, pageData{Title: "Logs · DexaFix", Tab: "admin", Section: "logs", User: &u, AdminLogs: view})
}
