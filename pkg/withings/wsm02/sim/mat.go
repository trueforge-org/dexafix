// Package matsim simulates a Withings Sleep mat (WSM02) for tests: it plays a scripted session
// against a server, speaks the mat's HTTP/1.1 keep-alive protocol over a raw connection, and reads
// the replies as the firmware does (explicit Content-Length, no Connection: close, a numeric
// status, a session id of at most 31 characters, and status 2555 means logging in again).
//
// It builds its own requests and parses replies without importing the protocol package, so it can
// check that package independently. It is test support: no production package may import it.
package matsim

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// The default values of a mat as it is set up: firmware 129.
const (
	DefaultFirmware = 129
	DefaultMfgID    = 1441909
	DefaultBattery  = 100
	DefaultHost     = "wsm02.test"
)

// StatusLoginAgain is the status with which the server asks the mat to log in again.
const StatusLoginAgain = 2555

// Mat is one simulated mat: who it is and how it talks.
type Mat struct {
	MAC      string // as the mat sends it
	Secret   string
	Firmware int // currentfw and appliver
	MfgID    int64
	Battery  int
	UserID   int64 // used when the session reply names no user
	Host     string
	Clock    func() time.Time // default time.Now
}

// New returns a mat with the default firmware values.
func New(mac, secret string) (*Mat, error) {
	m := &Mat{MAC: mac, Secret: secret, Firmware: DefaultFirmware, MfgID: DefaultMfgID, Battery: DefaultBattery, Host: DefaultHost}
	return m, m.Validate()
}

// Validate checks what a real mat could not be given.
func (m *Mat) Validate() error {
	if !validMAC(m.MAC) {
		return fmt.Errorf("matsim: MAC %q is not XX:XX:XX:XX:XX:XX", m.MAC)
	}
	if m.Secret == "" {
		return errors.New("matsim: empty secret")
	}
	return nil
}

func (m *Mat) now() time.Time {
	if m.Clock == nil {
		return time.Now()
	}
	return m.Clock()
}

// query is the fragment the firmware appends to every request.
func (m *Mat) query() string {
	return "appliver=" + itoa(int64(m.Firmware)) + "&appname=WSM02&apppfm=device"
}

// NewClient returns the firmware-like client for this mat, its Host header filled in from the mat.
func (m *Mat) NewClient(addr string, o ClientOptions) (*Client, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	o.Addr = addr
	if o.Host == "" {
		o.Host = m.Host
		if o.Host == "" {
			o.Host = DefaultHost
		}
	}
	return NewClient(o), nil
}

func validMAC(s string) bool {
	if len(s) != 17 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if i%3 == 2 {
			if c != ':' && c != '-' {
				return false
			}
		} else if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// SummaryData is the JSON summary a mat uploads on /maint type 1.
type SummaryData struct {
	StartDate          int64   `json:"startdate"`
	EndDate            int64   `json:"enddate"`
	Awake              int64   `json:"awake"`
	SleepLight         int64   `json:"sleep_light"`
	SleepDeep          int64   `json:"sleep_deep"`
	SleepRem           int64   `json:"sleep_rem"`
	DurationToBedOut   int64   `json:"durationtobedout"`
	Completed          int64   `json:"completed"`
	MicMuted           int64   `json:"mic_muted"`
	InProgress         int64   `json:"in_progress"`
	SnoringEpisodes    int64   `json:"snoring_episodes"`
	SDANN              int64   `json:"sdann"`
	SDNN               int64   `json:"sdnn"`
	SDNN1              int64   `json:"sdnn_1"`
	SDNN5              int64   `json:"sdnn_5"`
	RMSSD              int64   `json:"rmssd"`
	ApneaMedicalResult float64 `json:"apnea_medical_result"`
	ApneaMedicalStatus int64   `json:"apnea_medical_status"`
	AHIAsleepSum       int64   `json:"ahi_asleep_sum"`
	AHIAwakeSum        int64   `json:"ahi_awake_sum"`
}

// DetailRow is one 19-column minute of the CSV upload.
type DetailRow struct {
	UserID             int64
	StartTime          int64
	Stage              int
	StageBeforeRewrite int
	StillAwake         int
	HRTenths           int
	RRTenths           int
	Snoring            int
	Gain               int
	Pressure           int
	MCUTenths          int
	MicRMS             int
	Breathing          int
	AHI                int
	SDNN               int
	RMSSD              int
	AFib               int
	Movement           int
	HRVQuality         int
}

// LiveSample is one row of a storewamhf live upload; HR and RR are whole beats and breaths.
type LiveSample struct {
	Time       int64
	Stage      int
	HR         int
	RR         int
	Pressure   int
	Snoring    int
	Breathing  int
	AHI        int
	SDNN       int
	RMSSD      int
	Movement   int
	HRVQuality int
}

// ActivityData is the JSON object an activity upload carries in night_events.
type ActivityData struct {
	WakeupDuration            int64   `json:"wakeupduration"`
	LightSleepDuration        int64   `json:"lightsleepduration"`
	REMSleepDuration          int64   `json:"remsleepduration"`
	DeepSleepDuration         int64   `json:"deepsleepduration"`
	WakeupCount               int64   `json:"wakeupcount"`
	DurationToWakeup          int64   `json:"durationtowakeup"`
	HRAverage                 float64 `json:"hr_average"`
	HRMin                     float64 `json:"hr_min"`
	HRMax                     float64 `json:"hr_max"`
	RRAverage                 float64 `json:"rr_average"`
	RRMin                     float64 `json:"rr_min"`
	RRMax                     float64 `json:"rr_max"`
	Snoring                   int64   `json:"snoring"`
	SnoringEpisodeCount       int64   `json:"snoringepisodecount"`
	DurationToSleep           int64   `json:"durationtosleep"`
	BreathingEventProbability float64 `json:"breathing_event_probability"`
	ApneaActivated            bool    `json:"apnea_activated"`
	ApneaHypopneaIndex        float64 `json:"apnea_hypopnea_index"`
	MvtScoreAvg               float64 `json:"mvt_score_avg"`
	MvtActiveDuration         int64   `json:"mvt_active_duration"`
	RMSSDStartAvg             float64 `json:"rmssd_start_avg"`
	RMSSDEndAvg               float64 `json:"rmssd_end_avg"`
}

// ActivityStep is a /v2/activity request.
type ActivityStep struct {
	Update         bool
	ActivityID     string // empty on an update uses the id the last store reply gave
	UserID         int64  // 0 uses the user of the session
	Model          int
	Subcategory    int
	StartDate      int64
	EndDate        int64
	Completed      int
	InProgress     int
	SnoringEnabled int
	DebugData      string
	Data           *ActivityData
}

// EventStep is a /v2/event action=fire request.
type EventStep struct {
	Type   int
	Epoch  int64
	UserID int64 // 0 uses the user of the session
	TTL    int64
	Data   string // JSON; empty sends {}
}

// Step kinds of a scenario.
const (
	StepProbe    = "probe"   // /once action=probe
	StepLogin    = "login"   // /once get, then /session new with its hash
	StepLive     = "live"    // /v2/measure storewamhf
	StepCSV      = "csv"     // /maint type 4
	StepSummary  = "summary" // /maint type 1
	StepActivity = "activity"
	StepEvent    = "event"
	StepDelete   = "delete"
	StepDrop     = "drop"
)

// Step is one line of a scenario.
type Step struct {
	Kind string
	// Chunked sends the request body with Transfer-Encoding: chunked.
	Chunked bool
	// WrongSecret makes a login use a changed secret; the server is expected to answer 2555.
	WrongSecret bool
	Live        []LiveSample
	CSV         []DetailRow
	Summary     *SummaryData
	Activity    *ActivityStep
	Event       *EventStep
}

// Scenario is a scripted run.
type Scenario struct {
	Name  string
	Steps []Step
}

// Validate checks the kinds and required values of the steps.
func (sc Scenario) Validate() error {
	if len(sc.Steps) == 0 {
		return errors.New("matsim: scenario without steps")
	}
	for i, st := range sc.Steps {
		switch st.Kind {
		case StepProbe, StepLogin, StepLive, StepCSV, StepDelete, StepDrop:
		case StepSummary:
			if st.Summary == nil {
				return fmt.Errorf("matsim: step %d: summary without data", i+1)
			}
		case StepActivity:
			if st.Activity == nil {
				return fmt.Errorf("matsim: step %d: activity without a request", i+1)
			}
			if st.Activity.DebugData != "" && !jsonValid(st.Activity.DebugData) {
				return fmt.Errorf("matsim: step %d: debug_data is not JSON", i+1)
			}
		case StepEvent:
			if st.Event == nil {
				return fmt.Errorf("matsim: step %d: event without data", i+1)
			}
			if st.Event.Type < 0 || st.Event.Type > 255 || st.Event.Epoch < 0 || st.Event.Epoch > 1<<32-1 {
				return fmt.Errorf("matsim: step %d: event type or epoch out of range", i+1)
			}
			if st.Event.Data != "" && !jsonValid(st.Event.Data) {
				return fmt.Errorf("matsim: step %d: event data is not JSON", i+1)
			}
		default:
			return fmt.Errorf("matsim: step %d: unknown kind %q", i+1, st.Kind)
		}
	}
	return nil
}

// Call is one request and what the server answered.
type Call struct {
	Path   string
	Action string
	HTTP   int
	Status int
}

// Result is what a run found. Problems lists every way a reply did not fit the protocol; an error
// returned beside it means the run could not go on.
type Result struct {
	SessionID  string
	UTC        int64
	BLC        string
	SHA1       string
	Logins     int
	Relogins   int
	ActivityID int64
	Calls      []Call
	Problems   []string
}

// Err is nil when the run found no problem.
func (r *Result) Err() error {
	if len(r.Problems) == 0 {
		return nil
	}
	return errors.New(strings.Join(r.Problems, "; "))
}

// Session plays the default check-in of a mat: log in, then delete the session.
func (m *Mat) Session(ctx context.Context, c *Client) (*Result, error) {
	return m.Run(ctx, c, Scenario{Name: "session", Steps: []Step{{Kind: StepLogin}, {Kind: StepDelete}}})
}
