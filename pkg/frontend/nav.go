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
	Path  string                 // below /u/{id}
	Show  func(models.User) bool // nil: everyone
}

type navArea struct {
	Label string
	Tabs  []navTab // the first is where the area's own link goes, and everyone sees it
}

var navAreas = []navArea{
	{Label: "Body", Tabs: []navTab{
		{Key: "estimates", Label: "Daily estimates", Path: "estimates"},
		{Key: "dexa", Label: "DEXA scans", Path: "dexa"},
		{Key: "scale", Label: "Scale readings", Path: "scale"},
	}},
	{Label: "Health", Tabs: []navTab{
		{Key: "heart", Label: "Heart", Path: "heart"},
		{Key: "general", Label: "Wellbeing", Path: "general"},
		{Key: "other", Label: "Other", Path: "other", Show: func(u models.User) bool { return u.WithingsVerbose }},
	}},
}

// navLink is a link of the navigation. Current is its aria-current: "page" for the page shown,
// "true" for the area that holds it, empty otherwise.
type navLink struct{ Label, Href, Current string }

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
		l := navLink{Label: a.Label, Href: userPath(d.User.ID, a.Tabs[0].Path)}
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

// SubNav are the sub-tabs of the area of the page shown, nil outside the areas.
func (d pageData) SubNav() *subNav {
	for _, a := range navAreas {
		if d.User == nil || !a.holds(d.Tab) {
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
