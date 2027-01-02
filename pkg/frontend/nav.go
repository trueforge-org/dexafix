package frontend

import (
	"slices"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// The navigation of a signed-in person. navAreas is the one place that names the areas and their
// sub-tabs: the top bar, the phone's bottom bar and the sub-tabs are all drawn from it.

type navTab struct {
	Key   string // the pageData.Tab of its page
	Label string
	Path  string                 // below /u/{id}; empty is /u/{id} itself
	Show  func(models.User) bool // nil: everyone
}

type navArea struct {
	Label string
	Tabs  []navTab // the first is where the area's own link goes, and everyone sees it
	Add   bool     // drawn as the "+ Add data" button, "+ Add" in the phone's bar
}

var navAreas = []navArea{
	{Label: "Home", Tabs: []navTab{{Key: "home", Label: "Home"}}},
	{Label: "Body", Tabs: []navTab{
		{Key: "estimates", Label: "Daily estimates", Path: "estimates"},
		{Key: "dexa", Label: "DEXA scans", Path: "dexa"},
		{Key: "scale", Label: "Scale readings", Path: "scale"},
	}},
	{Label: "Health", Tabs: []navTab{
		{Key: "heart", Label: "Heart", Path: "heart"},
		{Key: "sleep", Label: "Sleep", Path: "sleep"},
		{Key: "wellbeing", Label: "Wellbeing", Path: "wellbeing"},
		{Key: "other", Label: "Other", Path: "other", Show: func(u models.User) bool { return u.WithingsVerbose }},
	}},
	{Label: "Friends", Tabs: []navTab{{Key: "friends", Label: "Friends", Path: "friends"}}},
	{Label: "Add data", Add: true, Tabs: []navTab{
		{Key: "add", Label: "Overview", Path: "add"},
		{Key: "add-dexa", Label: "DEXA scan", Path: "add/dexa"},
		{Key: "add-reading", Label: "Scale reading", Path: "add/reading"},
	}},
}

// navLink is a link of the navigation. Current is its aria-current: "page" for the page shown,
// "true" for the area that holds it, empty otherwise.
type navLink struct {
	Label, Href, Current string
	Apart                bool   // in a side list: leads out of the section, set apart from the rest
	Add                  bool   // the "Add data" button of the bar
	Group                string // in a side list: the heading above this entry, on the first of a group
}

type subNav struct {
	Label string
	Tabs  []navLink
}

func (a navArea) holds(tab string) bool {
	return slices.ContainsFunc(a.Tabs, func(t navTab) bool { return t.Key == tab })
}

// Nav are the links of the areas, for the top bar and the phone's bottom bar.
func (d pageData) Nav() []navLink {
	var out []navLink
	for _, a := range navAreas {
		l := navLink{Label: a.Label, Href: userPath(d.User.ID, a.Tabs[0].Path), Add: a.Add}
		switch {
		case d.Tab == a.Tabs[0].Key:
			l.Current = "page"
		case a.holds(d.Tab):
			l.Current = "true"
		}
		out = append(out, l)
	}
	return out
}

// SubNav are the sub-tabs of the area of the page shown, nil outside the areas and for an area of one
// page. The pages of a household have tabs of their own.
func (d pageData) SubNav() *subNav {
	if d.Tab == "households" && d.Household != nil {
		return d.householdNav()
	}
	for _, a := range navAreas {
		if d.User == nil || !a.holds(d.Tab) || len(a.Tabs) == 1 {
			continue
		}
		v := &subNav{Label: a.Label}
		for _, t := range a.Tabs {
			if t.Show != nil && !t.Show(*d.User) {
				continue
			}
			l := navLink{Label: t.Label, Href: userPath(d.User.ID, t.Path)}
			if d.Tab == t.Key {
				l.Current = "page"
			}
			v.Tabs = append(v.Tabs, l)
		}
		return v
	}
	return nil
}

// settingsSections are the pages of Settings, in the order of the side list. Section is
// pageData.Section; the default page has none.
var settingsSections = []struct{ Section, Label, Path string }{
	{"", "Profile", "settings"},
	{"body", "Body and method", "settings/body"},
	{"security", "Security", "settings/security"},
	{sectionShares, "Shares", "settings/shares"},
	{"data", "Your data", "settings/data"},
}

// SideList is the side list of Settings, with the way to the Households pages.
func (d pageData) SideList() subNav {
	v := subNav{Label: "Settings"}
	for _, s := range settingsSections {
		l := navLink{Label: s.Label, Href: userPath(d.User.ID, s.Path)}
		if d.Section == s.Section {
			l.Current = "page"
		}
		v.Tabs = append(v.Tabs, l)
	}
	v.Tabs = append(v.Tabs, navLink{Label: "Households", Href: userPath(d.User.ID, "households") + "?open=1", Apart: true})
	return v
}

// householdSections are the pages of one household, as tabs. A member who is not an owner has the
// overview only, and so no tabs.
var householdSections = []struct{ Section, Label, Path string }{
	{"", "Overview", ""},
	{"people", "People", "/people"},
	{"devices", "Devices", "/devices"},
	{"settings", "Settings", "/settings"},
}

// householdNav are the tabs of the household shown, nil for who does not own it.
func (d pageData) householdNav() *subNav {
	if !d.Household.Owner {
		return nil
	}
	v := &subNav{Label: d.Household.Name}
	for _, s := range householdSections {
		l := navLink{Label: s.Label, Href: householdPath(d.User.ID, d.Household.ID) + s.Path}
		if d.Section == s.Section {
			l.Current = "page"
		}
		v.Tabs = append(v.Tabs, l)
	}
	return v
}

// adminSections are the pages of Admin, in the order of the side list. Section is pageData.Section;
// the overview has none. Group is the heading above the first entry of a group. Also are the pages
// that belong to an entry and have none of their own. The Withings model is a page of its own, apart
// from Body and calibration.
var adminSections = []struct {
	Group, Section, Label, Path string
	Also                        []string
}{
	{Label: "Overview", Path: "/admin"},
	{Group: "People", Section: "users", Label: "Users", Path: adminUsersPath},
	{Section: "households", Label: "Households", Path: adminHouseholdsPath},
	{Section: "sign-in", Label: "Sign-in", Path: adminSignInPath},
	{Group: "Devices", Section: "scales", Label: "Scales and mats", Path: "/admin/scales", Also: []string{"sleep"}},
	{Section: "setup", Label: "Set-up", Path: "/admin/scales/setup"},
	{Section: "firmware", Label: "Firmware", Path: adminFirmwarePath},
	{Section: "overlays", Label: "Overlays", Path: adminOverlaysPath},
	{Section: "scale-observations", Label: "Diagnostics", Path: "/admin/scale-observations", Also: []string{"scale-unsupported-calls"}},
	{Group: "Server", Section: "server", Label: "Network", Path: adminServerPath},
	{Section: "email", Label: "E-mail", Path: adminEmailPath},
	{Section: "https", Label: "HTTPS", Path: adminHTTPSPath},
	{Section: "integrations", Label: "Integrations", Path: adminIntegrationsPath},
	{Section: "site", Label: "Analytics", Path: adminSitePath},
	{Group: "System", Section: "workers", Label: "Workers", Path: "/admin/workers"},
	{Section: "withings-model", Label: "Withings model", Path: "/admin/withings-model"},
	{Section: "audit", Label: "Audit log", Path: "/admin/audit"},
	{Section: "logs", Label: "Logs", Path: "/admin/logs"},
	{Section: "status", Label: "Status", Path: "/admin/status"},
}

// AdminList is the side list of the Admin pages.
func (d pageData) AdminList() subNav {
	v := subNav{Label: "Admin"}
	for _, s := range adminSections {
		l := navLink{Label: s.Label, Href: s.Path, Group: s.Group}
		switch {
		case d.Section == s.Section:
			l.Current = "page"
		case slices.Contains(s.Also, d.Section):
			l.Current = "true"
		}
		v.Tabs = append(v.Tabs, l)
	}
	return v
}

// DiagnosticsNav are the two pages of Admin -> Diagnostics.
func (d pageData) DiagnosticsNav() *subNav {
	v := &subNav{Label: "Diagnostics", Tabs: []navLink{
		{Label: "Scales seen", Href: "/admin/scale-observations"},
		{Label: "Unsupported calls", Href: "/admin/scale-unsupported-calls"},
	}}
	i := 0
	if d.Section == "scale-unsupported-calls" {
		i = 1
	}
	v.Tabs[i].Current = "page"
	return v
}
