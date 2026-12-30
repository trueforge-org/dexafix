package models

// The groups of ShareMetrics.
const (
	ShareGroupBody      = "Body"
	ShareGroupHeart     = "Heart"
	ShareGroupSleep     = "Sleep"
	ShareGroupWellbeing = "Wellbeing"
)

// The metrics that are neither a value of the daily estimates nor only a section.
const (
	ShareDexa        = "dexa"         // the DEXA scans, without notes and where they were made
	ShareSleepNights = "sleep-nights" // the nights of a Sleep mat with their scores, without audio
	ShareECG         = "ecg"          // the section and the recordings
	ShareDailyHeart  = "daily-heart-rate"
)

// ShareMetric is one thing a person can share. Section is set when it is a key of
// MeasurementSections; Estimate when it is a value of the daily estimates (estimate.Fields).
type ShareMetric struct {
	Key, Label, Group string
	Estimate, Section bool
}

// ShareMetrics is everything that can be shared, in the order of the form. What is not here is never
// shared: raw readings, notes, audio, impedance, the Withings details, and the personal details.
var ShareMetrics = []ShareMetric{
	{Key: "weight_kg", Label: "Weight", Group: ShareGroupBody, Estimate: true},
	{Key: "fat_ratio_pct", Label: "Body fat %", Group: ShareGroupBody, Estimate: true},
	{Key: "fat_mass_kg", Label: "Fat mass", Group: ShareGroupBody, Estimate: true},
	{Key: "fat_free_mass_kg", Label: "Fat-free mass", Group: ShareGroupBody, Estimate: true},
	{Key: "bone_mass_kg", Label: "Bone mass", Group: ShareGroupBody, Estimate: true},
	{Key: "lean_mass_kg", Label: "Lean mass", Group: ShareGroupBody, Estimate: true},
	{Key: "hydration_kg", Label: "Hydration", Group: ShareGroupBody, Estimate: true},
	{Key: "visceral_fat_index", Label: "Visceral fat index", Group: ShareGroupBody, Estimate: true},
	{Key: "bmi", Label: "BMI", Group: ShareGroupBody, Estimate: true},
	{Key: "fmi", Label: "FMI", Group: ShareGroupBody, Estimate: true},
	{Key: "lmi", Label: "LMI", Group: ShareGroupBody, Estimate: true},
	{Key: "ffmi", Label: "Height-adjusted FFMI", Group: ShareGroupBody, Estimate: true},
	{Key: "physique_score", Label: "Physique Score", Group: ShareGroupBody, Estimate: true},
	{Key: "ag_ratio", Label: "A/G ratio", Group: ShareGroupBody, Estimate: true},
	{Key: ShareDexa, Label: "DEXA scans", Group: ShareGroupBody},
	{Key: "blood-pressure", Label: "Blood pressure", Group: ShareGroupHeart, Section: true},
	{Key: "heart-rate", Label: "Heart rate", Group: ShareGroupHeart, Section: true},
	{Key: ShareDailyHeart, Label: "Heart rate through the day", Group: ShareGroupHeart, Section: true},
	{Key: "pulse-wave", Label: "Pulse wave velocity", Group: ShareGroupHeart, Section: true},
	{Key: ShareECG, Label: "ECG and atrial fibrillation", Group: ShareGroupHeart, Section: true},
	{Key: "blood-oxygen", Label: "Blood oxygen", Group: ShareGroupHeart, Section: true},
	{Key: "fitness", Label: "Fitness", Group: ShareGroupHeart, Section: true},
	{Key: "sleep-heart-rate", Label: "Heart rate in sleep", Group: ShareGroupSleep, Section: true},
	{Key: "breathing", Label: "Breathing rate in sleep", Group: ShareGroupSleep, Section: true},
	{Key: ShareSleepNights, Label: "Nights and scores of a Sleep mat", Group: ShareGroupSleep},
	{Key: "temperature", Label: "Temperature", Group: ShareGroupWellbeing, Section: true},
	{Key: "nerve-health", Label: "Nerve health", Group: ShareGroupWellbeing, Section: true},
}

// NormalizeShareMetrics returns the keys in the order of ShareMetrics without repeats, and false when
// one is unknown or there is none.
func NormalizeShareMetrics(keys []string) ([]string, bool) {
	want := make(map[string]bool, len(keys))
	for _, k := range keys {
		want[k] = true
	}
	var out []string
	for _, m := range ShareMetrics {
		if want[m.Key] {
			out = append(out, m.Key)
		}
	}
	return out, len(out) > 0 && len(out) == len(want)
}
