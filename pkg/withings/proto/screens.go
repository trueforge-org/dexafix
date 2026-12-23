package scaleproto

import (
	"strconv"
	"strings"
)

// ScreenIDs reads a screen list "2,1,3": one to 32 numbers of up to five digits. The empty string
// is an empty list (the person turned every screen off); anything else malformed is not ok.
//
// yow:mirror server/ts/screens.ts#screenIds
func ScreenIDs(cs string) ([]int, bool) {
	if cs == "" {
		return []int{}, true
	}
	parts := strings.Split(cs, ",")
	if len(parts) > 32 {
		return nil, false
	}
	ids := make([]int, len(parts))
	for i, p := range parts {
		if len(p) == 0 || len(p) > 5 {
			return nil, false
		}
		n := 0
		for _, c := range []byte(p) {
			if c < '0' || c > '9' {
				return nil, false
			}
			n = n*10 + int(c-'0')
		}
		ids[i] = n
	}
	return ids, true
}

// Choice is what a person can choose on one scale.
type Choice struct {
	// Fixed is the first screen of the list: the weight, which every scale shows first.
	Fixed int
	// Shown are the optional screens in order, Hidden the ones turned off or that can be added.
	Shown, Hidden []int
}

func unique(ids []int, fixed int) []int {
	out := []int{}
	seen := map[int]bool{fixed: true}
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func has(ids []int, id int) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// ScreenChoice works out what a person can choose. base is the list the scale gets without a choice,
// chosen the stored choice (nil for none) and offer the screens the model offers on top. ok is false
// when there is nothing to choose.
//
// yow:mirror server/ts/screens.ts#screenChoice
func ScreenChoice(base string, chosen *string, offer []int) (Choice, bool) {
	ids, ok := ScreenIDs(base)
	if !ok || len(ids) == 0 {
		return Choice{}, false
	}
	fixed := ids[0]
	current := unique(ids[1:], fixed)
	optional := unique(append(append([]int(nil), current...), offer...), fixed)
	if len(optional) == 0 {
		return Choice{}, false
	}
	shown := current
	if chosen != nil {
		if picked, ok := ScreenIDs(*chosen); ok {
			shown = []int{}
			for _, id := range unique(picked, -1) {
				if has(optional, id) {
					shown = append(shown, id)
				}
			}
		}
	}
	hidden := []int{}
	for _, id := range optional {
		if !has(shown, id) {
			hidden = append(hidden, id)
		}
	}
	return Choice{Fixed: fixed, Shown: shown, Hidden: hidden}, true
}

// ShownScreens is the "cs" to send: the base list unless the person made a valid choice.
//
// yow:mirror server/ts/screens.ts#shownScreens
func ShownScreens(base string, chosen *string, offer []int) string {
	if chosen == nil {
		return base
	}
	if _, ok := ScreenIDs(*chosen); !ok {
		return base
	}
	c, ok := ScreenChoice(base, chosen, offer)
	if !ok {
		return base
	}
	parts := []string{strconv.Itoa(c.Fixed)}
	for _, id := range c.Shown {
		parts = append(parts, strconv.Itoa(id))
	}
	return strings.Join(parts, ",")
}
