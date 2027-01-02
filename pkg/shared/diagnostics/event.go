// Package diagnostics defines recent operational events, not general log records.
package diagnostics

import (
	"encoding/hex"
	"strings"
	"time"
)

const (
	MaxBatch     = 32
	SourceLimit  = 200
	DefaultLimit = 100
	Retention    = 24 * time.Hour
	// MaxClockSkew allows small differences between hosts' clocks without pinning future rows.
	MaxClockSkew = time.Minute
)

type Service string

const (
	ServiceWeb    Service = "web"
	ServiceAPI    Service = "api"
	ServiceBody   Service = "body"
	ServiceYOW    Service = "yow"
	ServiceWorker Service = "worker"
)

func (s Service) Valid() bool {
	switch s {
	case ServiceWeb, ServiceAPI, ServiceBody, ServiceYOW, ServiceWorker:
		return true
	default:
		return false
	}
}

// Source is assigned by the receiver, never taken from an event. The backend must authorize the
// worker provider separately; a syntactically valid slug is not evidence of authorization.
type Source struct {
	Service  Service `json:"service"`
	Provider string  `json:"provider,omitempty"`
}

func (s Source) Valid() bool {
	if s.Service == ServiceWorker {
		return validProvider(s.Provider)
	}
	return s.Service.Valid() && s.Provider == ""
}

func validProvider(s string) bool {
	if len(s) == 0 || len(s) > 64 || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

type Level string

const (
	LevelInfo  Level = "info"
	LevelWarn  Level = "warn"
	LevelError Level = "error"
)

func (l Level) Valid() bool { return l == LevelInfo || l == LevelWarn || l == LevelError }

type Code string

const (
	CodeStarted               Code = "started"
	CodeStopped               Code = "stopped"
	CodeReady                 Code = "ready"
	CodeNotReady              Code = "not_ready"
	CodeDependencyUnavailable Code = "dependency_unavailable"
	CodeDependencyRecovered   Code = "dependency_recovered"
	CodeJobSucceeded          Code = "job_succeeded"
	CodeJobFailed             Code = "job_failed"
)

type definition struct {
	level   Level
	message string
	job     bool
}

// Each message and severity is fixed by its code. Producers cannot supply text or severity.
var definitions = map[Code]definition{
	CodeStarted:               {level: LevelInfo, message: "Service started"},
	CodeStopped:               {level: LevelInfo, message: "Service stopped"},
	CodeReady:                 {level: LevelInfo, message: "Service is ready"},
	CodeNotReady:              {level: LevelWarn, message: "Service is not ready"},
	CodeDependencyUnavailable: {level: LevelWarn, message: "Service dependency unavailable"},
	CodeDependencyRecovered:   {level: LevelInfo, message: "Service dependency recovered"},
	CodeJobSucceeded:          {level: LevelInfo, message: "Worker job succeeded", job: true},
	CodeJobFailed:             {level: LevelError, message: "Worker job failed", job: true},
}

func (c Code) Level() Level    { return definitions[c].level }
func (c Code) Message() string { return definitions[c].message }

var codesByLevel = map[Level][]string{
	LevelInfo:  {string(CodeStarted), string(CodeStopped), string(CodeReady), string(CodeDependencyRecovered), string(CodeJobSucceeded)},
	LevelWarn:  {string(CodeNotReady), string(CodeDependencyUnavailable)},
	LevelError: {string(CodeJobFailed)},
}

// CodesForLevel lists the fixed event codes with the given severity, for store filters.
func CodesForLevel(level Level) []string {
	return append([]string(nil), codesByLevel[level]...)
}

// Event is the source-free wire payload. The opaque ID is for retries, not for display or identity.
// Only worker job outcomes accept duration, and no free-form metadata is carried.
type Event struct {
	ID         string    `json:"id"`
	At         time.Time `json:"at"`
	Code       Code      `json:"code"`
	DurationMS int64     `json:"duration_ms,omitempty"`
}

func (e Event) ValidFor(service Service) bool {
	if !service.Valid() || len(e.ID) != 32 || strings.ToLower(e.ID) != e.ID {
		return false
	}
	var id [16]byte
	_, err := hex.Decode(id[:], []byte(e.ID))
	return err == nil && e.validFields() && (!definitions[e.Code].job || service == ServiceWorker)
}

func (e Event) validFields() bool {
	d, ok := definitions[e.Code]
	return ok && !e.At.IsZero() && (e.DurationMS == 0 || d.job && e.DurationMS > 0 && e.DurationMS <= Retention.Milliseconds())
}

// Entry is an event with its authenticated source. Display Code.Level and Code.Message to avoid
// treating the transport ID or any producer-supplied value as a log line.
type Entry struct {
	Event
	Source Source `json:"source"`
}

// Filter selects recent entries. Its zero value lists the latest DefaultLimit events.
type Filter struct {
	Service  Service
	Provider string
	Level    Level
	Limit    int
}

func (f Filter) Valid() bool {
	return (f.Service == "" || f.Service.Valid()) && (f.Level == "" || f.Level.Valid()) &&
		(f.Provider == "" || ((f.Service == "" || f.Service == ServiceWorker) && validProvider(f.Provider)))
}
