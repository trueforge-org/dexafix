package apiclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAdminLogsSendsOnlySetFiltersAndDecodesEntries(t *testing.T) {
	cases := []struct {
		name, source, level, wantQuery string
	}{
		{"unfiltered", "", "", ""},
		{"level only", "", "warn", "level=warn"},
		{"source only", "worker:mail", "", "source=worker%3Amail"},
		{"both", "worker:mail", "error", "level=error&source=worker%3Amail"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := clientFor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != Prefix+"/admin/logs" || r.URL.RawQuery != tc.wantQuery {
					t.Errorf("request = %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
				}
				fmt.Fprint(w, `{"entries":[{"timestamp":"2026-07-26T14:00:00+02:00","source":"api","level":"warn","message":"Ready"}],"sources":["api"]}`)
			})
			page, err := c.AdminLogs(context.Background(), tc.source, tc.level)
			if err != nil {
				t.Fatal(err)
			}
			if len(page.Entries) != 1 || len(page.Sources) != 1 || page.Sources[0] != "api" {
				t.Fatalf("page = %+v", page)
			}
			entry := page.Entries[0]
			if !entry.Timestamp.Equal(time.Date(2026, 7, 26, 12, 0, 0, 0, time.UTC)) ||
				entry.Source != "api" || entry.Level != "warn" || entry.Message != "Ready" {
				t.Errorf("entry = %+v", entry)
			}
		})
	}
}

func TestAdminLogsReportsBackendErrors(t *testing.T) {
	c := clientFor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"code":"step_up_required","message":"Enter your code."}`)
	})
	_, err := c.AdminLogs(context.Background(), "", "")
	if !IsCode(err, CodeStepUp) || !strings.Contains(err.Error(), "Enter your code.") {
		t.Fatalf("got %v", err)
	}
}

func TestAdminLogsReportsAnUnavailableBackend(t *testing.T) {
	c := clientFor(t, func(w http.ResponseWriter, r *http.Request) {
		conn, _, _ := w.(http.Hijacker).Hijack()
		conn.Close()
	})
	_, err := c.AdminLogs(context.Background(), "api", "")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}
