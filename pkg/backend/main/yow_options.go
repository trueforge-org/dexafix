package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	scalebackend "github.com/trueforge-org/dexafix/pkg/withings/backend"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

var scaleScreenNames = map[int]string{
	1: "Body fat", 2: "BMI", 3: "Heart rate", 4: "CO2", 5: "Umbrella", 6: "Weight trend", 7: "Body fat trend", 8: "Steps",
	10: "Weather (if available)", 11: "Weight", 12: "Pulse wave velocity", 13: "Heart rate variability", 14: "Body water",
	15: "Bone mass", 16: "Muscle mass", 18: "Vascular age", 19: "Nerve health (19)", 20: "ECG", 21: "Air quality",
	22: "Visceral fat", 23: "Nerve health (23)",
}

func scaleScreen(id int, fixed bool) apiclient.ScreenOption {
	name := scaleScreenNames[id]
	switch {
	case fixed && id == 2:
		name = "Weight + BMI"
	case fixed:
		name = "Weight"
	case name == "":
		name = fmt.Sprintf("Screen %d", id)
	}
	return apiclient.ScreenOption{ID: id, Name: name}
}

func scaleScreens(ids []int, fixedFirst bool) []apiclient.ScreenOption {
	var out []apiclient.ScreenOption
	for i, id := range ids {
		out = append(out, scaleScreen(id, fixedFirst && i == 0))
	}
	return out
}

func scaleChoice(c scaleproto.Choice, saved string, locked bool) *apiclient.ScreenChoiceView {
	return &apiclient.ScreenChoiceView{Fixed: scaleScreen(c.Fixed, true), Shown: scaleScreens(c.Shown, false), Hidden: scaleScreens(c.Hidden, false), Locked: locked, UseDefaults: saved == "", Stored: saved}
}

var scaleFeatureNames = map[int]string{
	devicemodel.FeatureECG: "ECG", devicemodel.FeaturePacemaker: "Pacemaker", devicemodel.FeatureAthlete: "Athlete", devicemodel.FeatureNerveResponse: "Nerve response (EDA)",
}

func (y yowDevices) Options(ctx context.Context, deviceID int64) (apiclient.ScaleOptions, map[int64]deviceOptions, error) {
	sc, err := y.s.yow.stores.ScaleByDevice(ctx, deviceID)
	if errors.Is(err, yowstore.ErrNotFound) {
		return apiclient.ScaleOptions{}, nil, nil
	}
	if err != nil {
		return apiclient.ScaleOptions{}, nil, err
	}
	m, _ := devicemodel.Lookup(sc.Model)
	options := apiclient.ScaleOptions{CanChoose: len(m.Screens) != 0, Catalogue: scaleScreens(m.Screens, false), CompositionNeedsScreen: m.CompositionNeedsScreen}
	if m.SetupSettings != nil {
		vals, source := scalebackend.EffectiveSetup(m, sc)
		options.Setup = &apiclient.ScaleSetupSettings{Source: source, Editable: true, Override: sc.SetupSettings != ""}
		if vals != nil {
			options.Setup.Values = &apiclient.ScaleSetupValues{IMT: vals.IMT, F: vals.F, G: vals.G}
		}
	}
	first, people, err := y.s.yow.svc.SlotConfigurations(ctx, sc, m)
	if err != nil {
		return options, nil, err
	}
	if options.CanChoose {
		options.NewScreenChoice = scaleChoice(first, "", false)
	}
	out := make(map[int64]deviceOptions, len(people))
	for id, p := range people {
		q := deviceOptions{Screens: scaleScreens(p.Screens, true), BodyType: p.BodyType}
		if p.Choice != nil {
			q.ScreenChoice = scaleChoice(*p.Choice, p.Stored, p.Locked)
		}
		if m.Features {
			b := p.Pacemaker
			q.Pacemaker = &b
			for _, id := range p.Features {
				q.Features = append(q.Features, apiclient.ScaleFeature{ID: id, Name: scaleFeatureNames[id]})
			}
		}
		out[id] = q
	}
	return options, out, nil
}

func (y yowDevices) SetSetup(ctx context.Context, deviceID int64, form apiclient.ScaleSetupForm) (string, error) {
	sc, err := y.s.yow.stores.ScaleByDevice(ctx, deviceID)
	if err != nil {
		return "", yowNotFound(err)
	}
	m, _ := devicemodel.Lookup(sc.Model)
	if m.SetupSettings == nil {
		return "This scale has no editable setup settings.", nil
	}
	var text string
	v := form.Values
	if form.Reset {
		if v != nil {
			return "Choose either Save or Reset.", nil
		}
	} else {
		if v == nil || v.IMT == nil || v.F == nil || v.G == nil {
			return "Enter all three setup settings.", nil
		}
		settings := devicemodel.SetupSettings{IMT: *v.IMT, F: *v.F, G: *v.G}
		if !scalebackend.ValidSetup(settings) {
			return "Impedance (imt) must be 0 or 1, f must be between 0 and 2147483647, and gravity (g) must be between 97600 and 98400.", nil
		}
		b, _ := json.Marshal(settings) // three integers always marshal
		text = string(b)
	}
	return "", yowNotFound(y.s.yow.stores.SetSetupSettings(ctx, deviceID, text))
}

func (s *Backend) yowAdminSetup(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := pathID(w, r, "id")
	if ok {
		s.saveDeviceSetup(w, r, id)
	}
}
