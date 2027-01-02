// Package frontend serves the HTML pages (Go templates + htmx). It has no database: everything else it asks of the backend through the internal API.
package frontend

import (
	"bytes"
	"embed"
	"errors"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	"github.com/trueforge-org/dexafix/pkg/shared/socketproxy"
	"github.com/trueforge-org/dexafix/pkg/shared/units"
)

//go:embed templates static
var assets embed.FS

var pages = []string{"index.html", "home.html", "dexa.html", "scale.html", "add.html", "heart.html", "ecg.html", "sleep.html", "sleep_night.html", "sleep_live.html", "sleep_calibration.html", "wellbeing.html", "withings_details.html", "other.html", "estimates.html", "settings.html", "admin.html", "adminworkers.html", "adminlogs.html", "yow_scales.html", "admin_sleep.html", "device_setup.html", "devices.html", "devices_owner.html", "devices_add.html", "adminwithingsmodel.html", "adminwithingsversions.html", "status.html", "docs.html", "docsindex.html", "terms.html", "privacy.html", "twofactor.html", "reset.html", "email_confirm.html", "households.html", "household.html", "household_import.html", "household_profile.html", "admin_households.html", "admin_firmware.html", "admin_overlays.html", "admin_scale_observations.html", "admin_scale_unsupported_calls.html", "friends.html", "friend.html", "share_invite.html"}

// assetURL returns the cache-busting URL of an embedded static file.
func (s *Frontend) assetURL(name string) string {
	if v, ok := s.assetVer[name]; ok {
		return "/static/" + name + "?v=" + v
	}
	return "/static/" + name
}

// Handler returns the root HTTP handler.
func (s *Frontend) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(assets, "static")
	mux.Handle("GET /static/", staticHandler(static, s.assetVer))

	mux.HandleFunc("GET /{$}", s.index)
	mux.HandleFunc("GET /docs", s.docsLanding)
	mux.HandleFunc("GET /docs/{section}/{page}", s.docsArticle)
	mux.HandleFunc("GET /docs-files/{path...}", s.docsFile)
	s.legalRoutes(mux)
	s.statusRoutes(mux)
	s.authRoutes(mux)
	s.adminRoutes(mux)
	s.twoFactorRoutes(mux)
	s.resetRoutes(mux)
	s.verifyRoutes(mux)
	s.passkeyRoutes(mux)
	mux.HandleFunc("GET /u/{id}", s.user(s.homePage))
	mux.HandleFunc("GET /u/{id}/attention", s.attentionBadge)

	mux.HandleFunc("GET /u/{id}/add", s.user(s.addPage))
	mux.HandleFunc("GET /u/{id}/add/dexa", s.user(func(w http.ResponseWriter, r *http.Request, u models.User) { s.dexaForm(w, r, u, "", http.StatusOK) }))
	mux.HandleFunc("GET /u/{id}/add/reading", s.user(func(w http.ResponseWriter, r *http.Request, u models.User) { s.readingForm(w, u, "", http.StatusOK) }))

	mux.HandleFunc("GET /u/{id}/dexa", s.user(func(w http.ResponseWriter, r *http.Request, u models.User) { s.dexaPage(w, r, u) }))
	mux.HandleFunc("POST /u/{id}/dexa", s.user(s.dexaCreate))
	mux.HandleFunc("POST /u/{id}/dexa/{item}/delete", s.user(s.dexaDelete))

	mux.HandleFunc("GET /u/{id}/scale", s.user(func(w http.ResponseWriter, r *http.Request, u models.User) { s.scalePage(w, r, u) }))
	mux.HandleFunc("POST /u/{id}/scale", s.user(s.scaleCreate))
	mux.HandleFunc("POST /u/{id}/scale/{item}/delete", s.user(s.scaleDelete))
	s.measurementsRoutes(mux)
	s.sleepRoutes(mux)
	s.sleepLiveRoutes(mux)
	s.sleepCalibrationRoutes(mux)
	s.deviceRoutes(mux)
	s.householdRoutes(mux)
	s.householdProfileRoutes(mux)
	s.householdSetupRoutes(mux)
	s.adminHouseholdRoutes(mux)
	s.adminFirmwareRoutes(mux)
	s.adminOverlayRoutes(mux)
	mux.HandleFunc("GET /admin/scale-observations", s.admin(s.adminScaleObservationsPage))
	mux.HandleFunc("GET /admin/scale-unsupported-calls", s.admin(s.adminScaleUnsupportedCallsPage))
	mux.HandleFunc("POST /admin/scale-unsupported-calls", s.admin(s.adminSaveScaleUnsupportedCalls))
	mux.HandleFunc("POST /admin/scale-unsupported-calls/clear", s.admin(s.adminClearScaleUnsupportedCalls))
	mux.HandleFunc("GET /u/{id}/estimates", s.user(s.estimatesPage))
	mux.HandleFunc("POST /u/{id}/estimates/columns", s.user(s.columnsSave))
	mux.HandleFunc("POST /u/{id}/estimates/charts", s.user(s.chartsSave))
	mux.HandleFunc("POST /u/{id}/estimates/uncertainty", s.user(s.uncertaintySave))
	for _, sec := range settingsSections {
		if sec.Section == sectionShares { // its data is not the settings page's: shareRoutes
			continue
		}
		mux.HandleFunc("GET /u/{id}/"+sec.Path, s.user(func(w http.ResponseWriter, r *http.Request, u models.User) {
			s.settingsPage(w, r, u, sec.Section, "", flashParam(r), http.StatusOK)
		}))
	}
	mux.HandleFunc("POST /u/{id}/settings", s.user(s.settingsSave))
	mux.HandleFunc("POST /u/{id}/units", s.user(s.unitsSave))
	mux.HandleFunc("POST /u/{id}/withings/auto", s.user(s.withingsAuto))
	mux.HandleFunc("POST /u/{id}/withings/verbose", s.user(s.withingsVerbose))
	mux.HandleFunc("GET /u/{id}/withings-details", s.user(s.withingsDetailsPage))
	mux.HandleFunc("POST /u/{id}/strengthlevel/push", s.user(s.strengthLevelPush))
	mux.HandleFunc("POST /u/{id}/strengthlevel/login", s.user(s.strengthLevelSaveLogin))
	mux.HandleFunc("POST /u/{id}/strengthlevel/sync", s.user(s.strengthLevelSync))
	mux.HandleFunc("GET /u/{id}/strengthlevel/status", s.user(s.strengthLevelStatus))
	mux.HandleFunc("POST /u/{id}/strengthlevel/day", s.user(s.strengthLevelDay))
	mux.HandleFunc("POST /u/{id}/strengthlevel/login/delete", s.user(s.strengthLevelDeleteLogin))

	s.shareRoutes(mux)
	s.friendRoutes(mux)
	s.integrationPageRoutes(mux)
	s.exportPageRoutes(mux)
	mux.HandleFunc("GET /ads.txt", s.adsTxt)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	s.frontendAPIRoutes(mux)
	// Same-origin checks protect the cookie-authenticated forms. The Apple callback arrives as a
	// cross-site POST and is protected by its signed state instead.
	// The check is rebuilt when the base URL changes, so it is looked up for every request.
	guarded := s.withVisitor(s.frontAuth(mux))
	sameOrigin := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.cop.Load().Handler(guarded).ServeHTTP(w, r)
	})
	var h http.Handler = s.altSvc(edge.SecureHeaders(edge.Compress(limitBody(sameOrigin))))
	if !s.unlimited { // shed floods here, before they become calls to the backend
		h = s.frontendLimiter()(h)
	}
	// The panel's socket stays open: it goes around the limits of requests, not around who may ask.
	pages, socket, program := h, s.ownerBridgeSocket(), s.programBridgeSocket()
	sleepLive := s.sleepLiveSocket()
	h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == ownerBridgeSocketPath && r.Method == http.MethodGet {
			socket.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == sleepLiveSocketPath && r.Method == http.MethodGet {
			sleepLive.ServeHTTP(w, r)
			return
		}
		// The DexaFix bridge's socket stays open too. Only an upgrade goes around the limits.
		if r.URL.Path == bridgeapi.PathSocket && socketproxy.Upgrade(r) && (s.apiHandler != nil || s.apiUpstream != nil) {
			program.ServeHTTP(w, r)
			return
		}
		pages.ServeHTTP(w, r)
	})
	return edge.LogRequests(s.proxyHeaders(h))
}

// limitBody is edge.LimitBody with a larger limit for the two forms of an import and the firmware
// upload, which carry a file. Their handlers read the body only for an administrator or owner.
func limitBody(next http.Handler) http.Handler {
	small := edge.LimitBody(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			switch {
			case importPath.MatchString(r.URL.Path):
				r.Body = http.MaxBytesReader(w, r.Body, apiclient.MaxImportForm)
				next.ServeHTTP(w, r)
				return
			case r.URL.Path == firmwareUploadPath:
				r.Body = http.MaxBytesReader(w, r.Body, apiclient.MaxFirmwareForm)
				next.ServeHTTP(w, r)
				return
			}
		}
		small.ServeHTTP(w, r)
	})
}

// pageData is the data passed to every template.
type pageData struct {
	Title  string
	Tab    string
	User   *models.User
	Users  []models.User
	Error  string
	Fields []field
	Rows   []row
	// Units are those of the weight inputs of the scale or DEXA form.
	Units units.Weight
	// Details are the rows of the Withings details page.
	Details []detailRow
	// Sections are the lists of the Heart, Sleep and Wellbeing pages.
	Sections []sectionView
	// ECG is one recording (the ECG page); ECGs, ECGPager and HeartDay are the recordings list and
	// the heart rate through a day on the Heart page, and RangeKey the range of its charts.
	ECG      *ecgView
	ECGs     []ecgView
	ECGPager *pager
	HeartDay *heartDayView
	RangeKey string
	// Ranges are the range links above the charts of the Heart, Sleep and Wellbeing pages.
	Ranges []chartOption
	// Devices are the devices Withings lists, on the first page of the Withings details.
	Devices []deviceView
	// Versions are the algorithm versions and the firmware guess of each device (details page), or
	// of each model of device over all users (the hidden research page).
	Versions []versionView
	Today    string
	Now      string
	// Timezone names the time zone of the date-times on the page (the user's).
	Timezone string

	Methods        []models.MethodInfo // measurement methods for the scale form
	Phases         []models.Phase      // the phases of the scan and scale forms
	AthleteDefault bool                // preset of the athlete-mode checkbox
	Ranking        []rankRow           // settings page
	Saved          string
	Section        string // settings pages: which one; empty for the default page (profile)

	Msg      string // flash message shown at the top of the estimates page
	Withings *integrationView
	Resync   bool // show the per-day re-import button

	EstFields   []estimate.Field
	EstRange    string // description of the period the daily table covers
	EstRangeKey string
	EstColumns  []estColumn // every column, for the picker
	EstRows     []estRow
	Cals        []calRow
	Smoother    []string      // what the Kalman smoother learned, one line each; empty when it is off
	Overview    *overviewView // summary above the estimates table, nil without data
	Pager       *pager        // scale page: links to older readings

	Home      *homeView      // the Home page
	Login     *loginView     // sign-in page
	TwoFactor *twoFactorView // second step of a sign-in
	Reset     *resetView     // password reset pages
	Verify    *verifyView    // e-mail confirmation pages

	// LastScan, LastReading and SendingScales are for the overview of Add data: the dates of the
	// newest entries (empty without one) and the shared scales the person is on.
	LastScan      string
	LastReading   string
	SendingScales []apiclient.MyDevice

	SLSend        bool                   // estimates page: show the button that sends one day to Strength Level
	StrengthLevel *slView                // Add data: only for users an administrator has enabled it for
	Security      *securityView          // settings page: password, tokens and linked accounts
	Workers       *apiclient.WorkersPage // the workers page of the Admin section
	AdminLogs     *adminLogsView         // the logs page of the Admin section
	YOWScales     *yowScalesView         // the scales page of the Admin section
	ScaleSetup    *scaleSetupView        // the scale setup wizard of the Admin section
	MyScales      *devicesView           // the person's own Scales page
	OwnerScale    *ownerScaleView        // the page of one scale, for its owners
	WithingsModel *wmView                // the Withings model page of the Admin section
	Status        *statusView            // the status page
	Households    *householdsView        // the person's Households page
	Household     *householdView         // the page of one household
	// Sleep is the Sleep mat part of the Sleep page.
	Sleep *sleepOverviewView
	// SleepNight is the detail of one Sleep mat night.
	SleepNight *sleepNightView
	// SleepLive is the Sleep mat live view page.
	SleepLive *sleepLiveView
	// SleepCalibration is the Sleep mat calibration page of an owner or administrator.
	SleepCalibration *sleepCalibrationView
	// AdminSleep is the Sleep devices page of the Admin section.
	AdminSleep *sleepDevicesView
	// HouseholdSleep are the Sleep mats and unassigned nights of a household, for owners.
	HouseholdSleep *sleepDevicesView
	// HouseholdMat is the Sleep mat whose page of its household is shown, 0 on the other pages.
	HouseholdMat int64
	// DeviceAdd is the page that starts adding a device.
	DeviceAdd *deviceAddView
	// Import is the import of a YourOwnWeigh backup into a household.
	Import *importView
	// Profile is a guest or child profile of a household.
	Profile          *profileView
	AllHouseholds    *adminHouseholdsView // the households page of the Admin section
	Firmware         *firmwareView        // the firmware page of the Admin section
	Overlays         *overlaysView        // the firmware overlays page of the Admin section
	Observations     *scaleObservationsView
	UnsupportedCalls *scaleUnsupportedCallsView
	Admin            *adminView // admin page
	// Shares is Settings -> Shares, Friends and Friend what others share with the person, and
	// Invite the page of a share's link.
	Shares  *sharesView
	Friends *friendsView
	Friend  *friendView
	Invite  *inviteView
	Track   *trackingView // optional analytics and ads: set for a public page only
	Docs    *docsView     // the documentation pages
}

func (s *Frontend) render(w http.ResponseWriter, page string, status int, data pageData) {
	var buf bytes.Buffer
	if err := s.tmpl[page].ExecuteTemplate(&buf, "layout", data); err != nil {
		log.Error().Err(err).Str("page", page).Msg("render failed")
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if data.Track != nil {
		// The one place the policy is widened, and only for what the administrator turned on.
		w.Header().Set("Content-Security-Policy", data.Track.csp())
	}
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

func (s *Frontend) fail(w http.ResponseWriter, err error) {
	var apiErr *apiclient.Error
	switch {
	case errors.Is(err, apiclient.ErrUnavailable):
		s.noteBackend(false)
		log.Error().Err(err).Msg("backend request failed")
		w.Header().Set("Retry-After", "5")
		http.Error(w, "DexaFix is temporarily unavailable, try again in a moment", http.StatusServiceUnavailable)
	case errors.As(err, &apiErr):
		switch apiErr.Status {
		case http.StatusNotFound, http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests:
			http.Error(w, apiErr.Message, apiErr.Status)
		case http.StatusInternalServerError:
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			http.Error(w, apiErr.Message, http.StatusBadRequest)
		}
	default:
		log.Error().Err(err).Msg("request failed")
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

func itemID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("item"), 10, 64)
	return id, err == nil
}

// initial returns the upper-cased first character of a name, for avatars.
func initial(name string) string {
	r, _ := utf8.DecodeRuneInString(strings.TrimSpace(name))
	if r == utf8.RuneError {
		return "?"
	}
	return strings.ToUpper(string(r))
}

func userPath(id int64, tab string) string {
	p := "/u/" + strconv.FormatInt(id, 10)
	if tab != "" {
		p += "/" + tab
	}
	return p
}
