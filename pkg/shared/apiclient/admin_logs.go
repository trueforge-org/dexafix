package apiclient

import (
	"context"
	"net/url"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
)

// AdminLogEntry is a recent operational event, not an audit or console log entry.
// Message is a display string derived from a fixed event code, not raw process output.
type AdminLogEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Source    string    `json:"source"`
	Level     string    `json:"level"`
	Message   string    `json:"message"`
}

// AdminLogsPage contains matching entries, newest first, and the sources offered by the filter.
type AdminLogsPage struct {
	Entries []AdminLogEntry `json:"entries"`
	Sources []string        `json:"sources"`
}

// AdminLogs returns a bounded view of recent logs. Source is web, api, body, yow or
// worker:<provider>; level is info, warn or error. Either can be empty to match all values.
func (c *Client) AdminLogs(ctx context.Context, source, level string) (AdminLogsPage, error) {
	query := url.Values{}
	if source != "" {
		query.Set("source", source)
	}
	if level != "" {
		query.Set("level", level)
	}
	path := "/admin/logs"
	if len(query) != 0 {
		path += "?" + query.Encode()
	}
	var page AdminLogsPage
	err := c.Get(ctx, path, &page)
	return page, err
}

// ReportDiagnostics sends a bounded batch of operational events from the web process over the
// frontend's service-authenticated internal link. The backend assigns the web source itself.
func (c *Client) ReportDiagnostics(ctx context.Context, events []diagnostics.Event) error {
	if events == nil {
		events = []diagnostics.Event{}
	}
	return c.Post(ctx, "/service/diagnostics", events, nil)
}
