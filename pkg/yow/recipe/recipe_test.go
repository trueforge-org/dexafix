package recipe

import (
	"strings"
	"testing"
)

const hash = "0000000000000000000000000000000000000000000000000000000000000000"

const goodYOW = `{"format":"YOW-recipe-v1","model":"WBS06","version":1,"sourceSize":1,"outputSize":2,"maxSize":3,
"expansionAt":4,"sourceSha256":"` + hash + `","outputSha256":"` + hash + `","resources":[{}],"writes":[{}]}`

const goodDerived = `{"format":"%s","id":"one","label":"One","description":"d","model":"WBS03","base":"yow1",
"writes":[{"offset":10,"length":2,"hex":"0011","beforeSha256":"` + hash + `"},{"offset":12,"length":1,"hex":"22","beforeSha256":"` + hash + `"}],
"outputSize":100,"outputSha256":"` + hash + `"}`

func derived(format string) string { return strings.Replace(goodDerived, "%s", format, 1) }

func complete(format string) string {
	return strings.Replace(goodYOW, `"format":"YOW-recipe-v1"`, `"format":"`+format+`","id":"one","label":"One","description":"d"`, 1)
}

func TestYOWRecipesAreReadStrictly(t *testing.T) {
	r, err := Parse([]byte(goodYOW))
	if err != nil || r.ID != "yow1" || r.Label != "YOW release 1" || r.Description != "" || r.Status() != StatusReleased ||
		r.Provenance() != ProvenanceYOW || r.Derived() || r.BaseName() != BaseStock {
		t.Fatal(r.ID, r.Label, r.Provenance(), r.BaseName(), err)
	}
	for name, change := range map[string][2]string{
		"an unknown field":   {`"version":1`, `"version":1,"surprise":1`},
		"an id":              {`"version":1`, `"version":1,"id":"yow1"`},
		"a label":            {`"version":1`, `"version":1,"label":""`},
		"a description":      {`"version":1`, `"version":1,"Description":null`},
		"a base":             {`"version":1`, `"version":1,"base":"stock"`},
		"another format":     {"YOW-recipe-v1", "YOW-recipe-v2"},
		"an unknown model":   {"WBS06", "WBS99"},
		"our name as model":  {"WBS06", "WS30"},
		"no version":         {`"version":1`, `"version":0`},
		"no stock size":      {`"sourceSize":1`, `"sourceSize":0`},
		"no output size":     {`"outputSize":2`, `"outputSize":0`},
		"no maximum size":    {`"maxSize":3`, `"maxSize":0`},
		"no expansion place": {`"expansionAt":4`, `"expansionAt":3`},
		"no stock hash":      {`"sourceSha256":"` + hash, `"sourceSha256":"x`},
		"no output hash":     {`"outputSha256":"` + hash, `"outputSha256":"x`},
		"no resources":       {`"resources":[{}]`, `"resources":[]`},
		"no writes":          {`"writes":[{}]`, `"writes":[]`},
		"a second value":     {`"writes":[{}]}`, `"writes":[{}]} {}`},
		"trailing garbage":   {`"writes":[{}]}`, `"writes":[{}]} x`},
		"not JSON":           {`{"format"`, `"format"`},
	} {
		if _, err := Parse([]byte(strings.Replace(goodYOW, change[0], change[1], 1))); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestDerivedRecipesAreReadStrictlyInBothFormats(t *testing.T) {
	for _, format := range []string{FormatRecipeV1, FormatRecipeV2} {
		t.Run(format, func(t *testing.T) {
			good := derived(format)
			r, err := Parse([]byte(good))
			if err != nil {
				t.Fatal(err)
			}
			if !r.Derived() || r.BaseName() != "yow1" || r.Status() != StatusCustom || r.Provenance() != ProvenanceDexaFix ||
				r.ID != "one" || r.Model != "WBS03" || r.OutputSize != 100 || len(r.Writes) != 2 {
				t.Fatalf("parsed %+v", r)
			}
			for name, change := range map[string][2]string{
				"an unknown field":      {`"id"`, `"expansionSize":1,"id"`},
				"another format":        {format, "YOW-recipe-v1"},
				"a bad id":              {`"one"`, `"../one"`},
				"no label":              {`"One"`, `""`},
				"an unknown model":      {"WBS03", "WBS99"},
				"a base that is a path": {`"yow1"`, `"../x"`},
				"no base":               {`"base":"yow1",`, ``},
				"YOW's kind of id":      {`"one"`, `"yow9"`},
				"the id stock":          {`"one"`, `"stock"`},
				"a negative size":       {`"outputSize":100`, `"outputSize":-1`},
				"a bad output hash":     {`"outputSha256":"` + hash, `"outputSha256":"x`},
				"odd hex":               {`"0011"`, `"001"`},
				"another length":        {`"length":2`, `"length":3`},
				"an empty write":        {`"length":2,"hex":"0011"`, `"length":0,"hex":""`},
				"writes that overlap":   {`"offset":12`, `"offset":11`},
				"a huge offset":         {`"offset":12`, `"offset":2000000000`},
				"a bad before-hash":     {`"beforeSha256":"` + hash, `"beforeSha256":"x`},
				"an unsealed write":     {`,"beforeSha256":"` + hash + `"`, ``},
				"no output size yet":    {`"outputSize":100`, `"outputSize":0`},
				"no output hash yet":    {`"outputSha256":"` + hash + `"`, `"outputSha256":""`},
				"no writes at all":      {`"writes":[`, `"writes":[],"writes":[`},
				"a second JSON object":  {`"outputSize":100`, `"outputSize":100}{"a":1`},
				"a complete field":      {`"id"`, `"version":1,"id"`},
				"a stock version":       {`"id"`, `"stockVersion":1000,"id"`},
				"a release status":      {`"id"`, `"releaseStatus":"released","id"`},
				"a resources field":     {`"id"`, `"resources":[{}],"id"`},
			} {
				data := strings.Replace(good, change[0], change[1], 1)
				if name == "no writes at all" {
					data = good[:strings.Index(good, `"writes"`)] + `"writes":[]}`
				}
				if _, err := Parse([]byte(data)); err == nil {
					t.Errorf("%s was accepted", name)
				}
			}
			draft := strings.Replace(good, `"outputSize":100,"outputSha256":"`+hash+`"`, `"outputSize":0`, 1)
			if _, err := ParseDraft([]byte(draft)); err != nil {
				t.Errorf("an unsealed draft: %v", err)
			}
			if _, err := Parse([]byte(draft)); err == nil {
				t.Error("an unsealed draft was accepted as sealed")
			}
		})
	}
	// A derived recipe based on stock is valid.
	if r, err := Parse([]byte(strings.Replace(derived(FormatRecipeV2), `"base":"yow1"`, `"base":"stock"`, 1))); err != nil || !r.Derived() || r.BaseName() != BaseStock {
		t.Fatal(r, err)
	}
	for name, data := range map[string]string{
		"YOW":      goodYOW,
		"image v1": complete(FormatImageV1),
		"v2":       complete(FormatRecipeV2),
	} {
		if _, err := ParseDraft([]byte(data)); err == nil {
			t.Errorf("a complete recipe (%s) was accepted as a draft", name)
		}
	}
}

func TestCompleteDexaFixRecipesAreReadStrictlyInBothFormats(t *testing.T) {
	for _, format := range []string{FormatImageV1, FormatRecipeV2} {
		t.Run(format, func(t *testing.T) {
			good := complete(format)
			r, err := Parse([]byte(good))
			if err != nil || r.ID != "one" || r.Label != "One" || r.Description != "d" || r.Model != "WBS06" ||
				r.Provenance() != ProvenanceDexaFix || r.Derived() || r.BaseName() != BaseStock || r.Status() != StatusReleased {
				t.Fatal(r, err)
			}
			for name, change := range map[string][2]string{
				"no id":            {`"id":"one",`, ``},
				"a bad id":         {`"one"`, `"../one"`},
				"YOW's kind of id": {`"one"`, `"yow2"`},
				"the id stock":     {`"one"`, `"stock"`},
				"no label":         {`"One"`, `""`},
				"no description":   {`"description":"d"`, `"description":""`},
				"an id of a kind":  {`"id":"one"`, `"id":5`},
				"an unknown field": {`"version":1`, `"version":1,"surprise":1`},
				"a base":           {`"version":1`, `"base":"stock","version":1`},
			} {
				if _, err := Parse([]byte(strings.Replace(good, change[0], change[1], 1))); err == nil {
					t.Errorf("%s was accepted", name)
				}
			}
		})
	}
}
