// Package models holds the domain types shared by the store, estimator and web layers.
package models

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// SourceManual is the source of readings entered by hand.
const SourceManual = "manual"

// SourceReview is the source of the made-up data of a review user. It is reserved: only the server
// writes it, so that removing it can never remove anything else.
const SourceReview = "review"

// ReviewScanFacility is the facility of a made-up DEXA scan of a review user. Scans have no source,
// so this is how they are told apart.
const ReviewScanFacility = "DexaFix review data (made up)"

// SourceYOW is the source of readings a WBS13 scale on YOW firmware sends to this server.
const SourceYOW = "yow"

// WithingsFamily reports whether a source holds readings that a Withings scale took (or a scale that
// sends the same values): the Withings model, the algorithm versions and the estimates treat them alike.
func WithingsFamily(source string) bool {
	return source == "withings" || source == SourceYOW
}

// Measurement methods: how a scale/body-composition reading was obtained.
const (
	MethodScale       = "scale"       // bioimpedance smart scale (Withings, manual entry from a scale)
	MethodHydrostatic = "hydrostatic" // underwater weighing
	MethodBodPod      = "bodpod"      // air displacement plethysmography
	MethodCaliper     = "caliper"     // skinfold calipers
	MethodTape        = "tape"        // tape measure / Navy formula
	MethodVisualAI    = "visual-ai"   // AI estimate from photos
	// MethodManualEntry is a value typed into an app (for example a body fat % entered by hand in
	// the Withings app): how it was measured is unknown, so it ranks last by default.
	MethodManualEntry = "manual-entry"
)

// MethodInfo describes a measurement method for forms.
type MethodInfo struct {
	Key   string
	Label string
}

// Methods lists all methods in the default accuracy order (most accurate first).
var Methods = []MethodInfo{
	{MethodHydrostatic, "Hydrostatic weighing"},
	{MethodBodPod, "BodPod"},
	{MethodCaliper, "Skinfold caliper"},
	{MethodScale, "Smart scale (Withings, manual)"},
	{MethodTape, "Tape / Navy formula"},
	{MethodVisualAI, "Visual AI"},
	{MethodManualEntry, "Typed into an app (unknown method)"},
}

// DefaultRanking returns the method keys in the default accuracy order.
func DefaultRanking() []string {
	out := make([]string, len(Methods))
	for i, m := range Methods {
		out[i] = m.Key
	}
	return out
}

// ValidMethod reports whether key is a known method.
func ValidMethod(key string) bool {
	for _, m := range Methods {
		if m.Key == key {
			return true
		}
	}
	return false
}

// NormalizeRanking drops unknown and duplicate keys and appends missing methods in default order,
// so the result always contains every method exactly once.
func NormalizeRanking(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, k := range in {
		if ValidMethod(k) && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, m := range Methods {
		if !seen[m.Key] {
			out = append(out, m.Key)
		}
	}
	return out
}

// User roles.
const (
	RoleUser  = "user"
	RoleAdmin = "admin"
)

// ProviderLocal is the identity provider of username and password sign-in.
const ProviderLocal = "local"

// ProviderPasskey is the pseudo-provider of passkey sign-in. Like ProviderLocal it cannot be used
// as the short name of an external provider.
const ProviderPasskey = "passkey"

// The values of User.Sex.
const (
	SexMale     = "male"
	SexFemale   = "female"
	SexIntersex = "intersex"
)

// ValidSex reports whether s is a value of User.Sex or empty (not entered).
func ValidSex(s string) bool {
	return s == "" || s == SexMale || s == SexFemale || s == SexIntersex
}

// Kinds of external sign-in provider.
const (
	ProviderKindOIDC   = "oidc"   // OpenID Connect with discovery, e.g. Google
	ProviderKindApple  = "apple"  // Sign in with Apple: OIDC with a generated client secret
	ProviderKindOAuth2 = "oauth2" // plain OAuth 2.0 with a userinfo endpoint
)

// Identity is one way a user can sign in, independent of the user record itself.
type Identity struct {
	UserID   int64
	Provider string
	// Subject identifies the account at the provider. For ProviderLocal it is the user id.
	Subject string
	// Secret holds the password hash for ProviderLocal and is empty otherwise.
	Secret    string
	CreatedAt time.Time
}

// TOTP is a user's time-based one-time password setup (two-step verification).
type TOTP struct {
	UserID      int64
	Secret      string // the shared secret, decrypted
	LastStep    int64  // newest 30-second step that was accepted
	Confirmed   bool   // false while the user is still setting it up
	ConfirmedAt time.Time
	CreatedAt   time.Time
}

// Passkey is a WebAuthn credential of a user, used to sign in without a password.
type Passkey struct {
	CredentialID string // base64url
	UserID       int64
	Name         string
	Credential   string // JSON of the WebAuthn credential: public key, transports, flags
	SignCount    uint32
	CreatedAt    time.Time
	LastUsedAt   *time.Time
}

// Session is a signed-in browser session. The token itself is never stored, only its hash.
type Session struct {
	UserID    int64
	Method    string // how the user signed in: ProviderLocal, ProviderPasskey or a provider slug
	CreatedAt time.Time
	ExpiresAt time.Time
}

// ScopeApp is the scope of the phone app's access token; a personal access token has none.
const ScopeApp = "app"

// AccessToken is an access token of a user. Only a hash of the token is stored.
type AccessToken struct {
	ID         int64
	UserID     int64
	Name       string
	Prefix     string // the first characters of the token, to recognise it in lists
	Scope      string // "" opens the whole public API, ScopeApp only what the phone app needs
	Hash       string
	CreatedAt  time.Time
	LastUsedAt *time.Time
	ExpiresAt  *time.Time
}

// AuthProvider is an external sign-in provider added by an administrator.
type AuthProvider struct {
	Slug         string
	Label        string
	Kind         string
	Issuer       string // OIDC issuer URL
	AuthURL      string // plain OAuth 2.0 endpoints
	TokenURL     string
	UserinfoURL  string
	ClientID     string
	ClientSecret string // for Apple: the PEM private key the client secret is signed with
	AppleTeamID  string
	AppleKeyID   string
	Scopes       string // space separated
	SubjectClaim string // plain OAuth 2.0: the userinfo field that identifies the account
	NameClaim    string // preferred claim for naming new users
	AllowSignup  bool   // create an account on the first sign-in
	CreatedAt    time.Time
}

// AuthProviderMetadata is what a worker learned from an identity provider: its endpoints and the
// keys its ID tokens are signed with. The backend verifies tokens against it and never connects out.
type AuthProviderMetadata struct {
	Slug        string
	Issuer      string
	AuthURL     string
	TokenURL    string
	UserinfoURL string
	JWKS        string // the provider's JSON Web Key Set, as served
	FetchedAt   time.Time
}

// User is a person whose measurements are tracked.
type User struct {
	ID int64 `json:"id"`
	// Username is the unique handle of the account (see ValidUsername); it is compared without regard
	// to case. People sign in with their e-mail address, not with it.
	Username string `json:"username"`
	// FirstName and LastName are optional personal details; they are not used to sign in.
	FirstName string    `json:"first_name"`
	LastName  string    `json:"last_name"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
	// ProfileHousehold is the household a guest or child profile belongs to, and 0 for an account.
	// A profile has no way of signing in; its household's owners look after it.
	ProfileHousehold int64 `json:"-"`
	// Email signs the user in and identifies them, unique per user. It is empty for accounts that
	// only sign in through a provider that did not vouch for an address. External providers never
	// match accounts by it.
	Email    string   `json:"email"`
	HeightCm *float64 `json:"height_cm,omitempty"`
	// BirthDate is the day the user was born (midnight UTC), nil when not entered. The age at a
	// reading follows from it. It is personal data and is encrypted in the database.
	BirthDate *time.Time `json:"birth_date,omitempty"`
	// Sex is "male", "female" or "intersex"; empty when not entered. It is personal data and is
	// encrypted in the database.
	Sex string `json:"sex,omitempty"`
	// Timezone is an IANA time zone name such as "Europe/Amsterdam". It decides which calendar
	// day a reading belongs to and how manual date-times are read and shown. Empty means UTC.
	Timezone string `json:"timezone"`
	// AthleteDefault presets athlete mode for new readings and imports.
	AthleteDefault bool `json:"athlete_default"`
	// WeightSmoothingOff and DexaCalibrationOff are the user's switches for the estimates: without
	// the 7-day average, and without any correction from DEXA scans. Both are on by default, so the
	// fields say what is off. The public API shows them in the user's settings.
	WeightSmoothingOff, DexaCalibrationOff bool `json:"-"`
	// MethodRanking lists methods most accurate first. Always contains every method.
	MethodRanking []string `json:"method_ranking"`
	// HiddenColumns lists the daily table columns the user has hidden.
	HiddenColumns []string `json:"-"`
	// ChartFields lists the graphs of the estimates chart. Nil means the user never chose; an empty
	// list means they chose to show none.
	ChartFields []string `json:"-"`
	// HideSDChart and HideSDTiles hide the uncertainty of the estimates (which the Kalman
	// smoother gives): the band around the graphs and the ± on the tiles. Both are shown until the
	// user hides them.
	HideSDChart, HideSDTiles bool `json:"-"`
	// WeightUnit and HeightUnit are the units the user reads and types in (see pkg/shared/units);
	// empty means kg and cm. Stored values are always in kg and cm.
	WeightUnit, HeightUnit string `json:"-"`
	// StrengthLevelAuto is set by an administrator. It lets the user store their Strength Level
	// login and sync body readings to it automatically.
	StrengthLevelAuto bool `json:"-"`
	// StrengthLevelBulk additionally allows the multi-day sync on the settings page. It needs
	// StrengthLevelAuto.
	StrengthLevelBulk bool `json:"-"`
	// ReviewUser is set by an administrator on an account that holds made-up data for the reviewers of
	// an app store. Such an account is never an administrator.
	ReviewUser bool `json:"-"`
	// WithingsAutoAllowed is set by an administrator; WithingsAuto is the user's own switch for the
	// daily sync of the last two days from Withings. It only counts while both are set.
	WithingsAutoAllowed bool `json:"-"`
	WithingsAuto        bool `json:"-"`
	// WithingsVerboseAllowed is set by an administrator; WithingsVerbose is the user's own switch for
	// the verbose Withings details (every value and the raw group of each import). Taking the
	// permission away clears the switch.
	WithingsVerboseAllowed bool `json:"-"`
	WithingsVerbose        bool `json:"-"`
	// StrengthLevelPushAllowed is set by an administrator; StrengthLevelPush is the user's own switch
	// for sending the last days to Strength Level whenever new scale data arrives. Both need
	// StrengthLevelAuto.
	StrengthLevelPushAllowed bool `json:"-"`
	StrengthLevelPush        bool `json:"-"`
	// JobPriority (1-100) orders the user's worker jobs among those of other users: a higher number
	// goes first. Administrators' jobs always go before everyone's. Set by an administrator.
	JobPriority int `json:"-"`
	// DataVersion changes whenever the scans, readings or settings that estimates are computed
	// from change, in any way and from any process. Cached results are valid for one version.
	DataVersion int64 `json:"-"`
}

// ScaleReading is a single smart-scale measurement. Fields are aligned with Withings measure types.
// Source and ExternalID make imports idempotent (e.g. Source "withings", ExternalID = grpid).
type ScaleReading struct {
	ID               int64     `json:"id"`
	UserID           int64     `json:"user_id"`
	MeasuredAt       time.Time `json:"measured_at"`
	WeightKg         *float64  `json:"weight_kg,omitempty"`
	FatRatioPct      *float64  `json:"fat_ratio_pct,omitempty"`
	FatMassKg        *float64  `json:"fat_mass_kg,omitempty"`
	FatFreeMassKg    *float64  `json:"fat_free_mass_kg,omitempty"`
	MuscleMassKg     *float64  `json:"muscle_mass_kg,omitempty"`
	HydrationKg      *float64  `json:"hydration_kg,omitempty"`
	BoneMassKg       *float64  `json:"bone_mass_kg,omitempty"`
	VisceralFatIndex *float64  `json:"visceral_fat_index,omitempty"`
	Source           string    `json:"source"`
	Method           string    `json:"method"`
	AthleteMode      bool      `json:"athlete_mode"`
	// AthleteSet says that a person gave AthleteMode, so that the fat method of an import does not
	// replace it (ApplyFatMethod).
	AthleteSet bool    `json:"athlete_set,omitempty"`
	ExternalID *string `json:"external_id,omitempty"`
	// Device and Meta say which device produced an imported reading and with which version of its
	// algorithm (the metadata of its weight value); both are empty for a reading typed in.
	Device *DeviceRef `json:"device,omitempty"`
	Meta   *ValueMeta `json:"meta,omitempty"`
	// The conditions of the weigh-in, all optional, as on DexaScan: fasted (true or false when
	// known), exercise or carbohydrate loading in the last 24 hours, and a Phase.
	Fasted        *bool     `json:"fasted,omitempty"`
	LoadedLastDay *bool     `json:"loaded_last_day,omitempty"`
	Phase         string    `json:"phase,omitempty"`
	Notes         string    `json:"notes,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

// DexaScan is a single DEXA scan result.
type DexaScan struct {
	ID         int64     `json:"id"`
	UserID     int64     `json:"user_id"`
	MeasuredAt time.Time `json:"measured_at"`
	// TakenAt is the moment the scan was done, when it is known. MeasuredAt stays the calendar date
	// (a UTC midnight); TakenAt falls on that date in the user's time zone. The estimates pair the
	// scan with the scale reading nearest to it.
	TakenAt *time.Time `json:"taken_at,omitempty"`
	// How and where the scan was done, all optional. A change of scanner or software can look like a
	// change of the body, and a scan after a fast, or after exercise or carbohydrate loading, reads
	// lean mass differently.
	Facility string `json:"facility,omitempty"`
	Scanner  string `json:"scanner,omitempty"`
	// Fasted: true or false when known. LoadedLastDay: exercise or carbohydrate loading in the last 24 hours.
	Fasted        *bool `json:"fasted,omitempty"`
	LoadedLastDay *bool `json:"loaded_last_day,omitempty"`
	// Phase is one of Phases, or empty.
	Phase             string   `json:"phase,omitempty"`
	WeightKg          *float64 `json:"weight_kg,omitempty"`
	FatRatioPct       *float64 `json:"fat_ratio_pct,omitempty"`
	FatMassKg         *float64 `json:"fat_mass_kg,omitempty"`
	FatFreeMassKg     *float64 `json:"fat_free_mass_kg,omitempty"`
	LeanMassKg        *float64 `json:"lean_mass_kg,omitempty"`
	BoneMassKg        *float64 `json:"bone_mass_kg,omitempty"`
	VisceralFatMassKg *float64 `json:"visceral_fat_mass_kg,omitempty"`
	BMDGCm2           *float64 `json:"bmd_g_cm2,omitempty"`
	TScore            *float64 `json:"t_score,omitempty"`
	ZScore            *float64 `json:"z_score,omitempty"`
	AndroidFatPct     *float64 `json:"android_fat_pct,omitempty"`
	GynoidFatPct      *float64 `json:"gynoid_fat_pct,omitempty"`
	// Fat mass of the android and gynoid regions, from the DEXA report.
	AndroidFatMassKg *float64 `json:"android_fat_mass_kg,omitempty"`
	GynoidFatMassKg  *float64 `json:"gynoid_fat_mass_kg,omitempty"`
	// Set when the matching kg value was not entered but worked out from the percentage (never stored).
	AndroidFatMassEstimated bool      `json:"android_fat_mass_estimated,omitempty"`
	GynoidFatMassEstimated  bool      `json:"gynoid_fat_mass_estimated,omitempty"`
	Notes                   string    `json:"notes,omitempty"`
	CreatedAt               time.Time `json:"created_at"`
}

// AuditEvent records something security-relevant that happened: a sign-in, a change to an account,
// an export or an administrator's action. Detail never holds credentials or other personal data.
type AuditEvent struct {
	ID       int64     `json:"id"`
	At       time.Time `json:"at"`
	ActorID  *int64    `json:"actor_id"`  // who did it; nil for anonymous requests and deleted users
	TargetID *int64    `json:"target_id"` // whose account it concerns; nil when none or deleted
	Action   string    `json:"action"`
	Detail   string    `json:"detail,omitempty"`
	IP       string    `json:"ip,omitempty"` // cleared when the user is deleted, dropped after the retention period
}

// NormalizeEmail returns the canonical form of an e-mail address, used to compare addresses.
func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// MaxUsernameLen and MinUsernameLen bound a username in bytes (it is ASCII).
const (
	MinUsernameLen = 2
	MaxUsernameLen = 32
	// MaxPersonNameLen bounds a first or last name, in characters.
	MaxPersonNameLen = 64
)

// ValidUsername reports whether s can be a new username: 2 to 32 letters, digits, '.', '_' or '-',
// starting with a letter or a digit.
func ValidUsername(s string) bool {
	if len(s) < MinUsernameLen || len(s) > MaxUsernameLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case i > 0 && (c == '.' || c == '_' || c == '-'):
		default:
			return false
		}
	}
	return true
}

// CleanPersonName trims a first or last name. ok is false when it is longer than MaxPersonNameLen
// characters or holds a control character. An empty name is fine: both are optional.
func CleanPersonName(s string) (name string, ok bool) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > MaxPersonNameLen {
		return "", false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return s, true
}

// DisplayName is what the app calls the user: the first name when there is one, else the username.
func (u User) DisplayName() string {
	if u.FirstName != "" {
		return u.FirstName
	}
	return u.Username
}

// FullName is the first and last name together, or the username when neither is set.
func (u User) FullName() string {
	if n := strings.TrimSpace(u.FirstName + " " + u.LastName); n != "" {
		return n
	}
	return u.Username
}

// IsProfile reports whether the user is a guest or child profile of a household, not an account.
func (u User) IsProfile() bool { return u.ProfileHousehold != 0 }

// IsAdmin reports whether the user has the administrator role.
func (u User) IsAdmin() bool { return u.Role == RoleAdmin }

// Location returns the user's time zone, or UTC when none is set or it cannot be loaded.
func (u User) Location() *time.Location {
	if u.Timezone == "" {
		return time.UTC
	}
	if loc, err := time.LoadLocation(u.Timezone); err == nil {
		return loc
	}
	return time.UTC
}
