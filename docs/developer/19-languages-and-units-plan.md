# Languages and units plan

**Status: phase 1 is implemented** (weight, body masses, height and the decimal
comma); see [Units](../user/01-using-the-app.md#units). The rest is a proposal:
Fahrenheit, mmol/L and other languages than English. "How it works today"
describes the code before phase 1.

## Summary

- **Store what is stored today** (kg, cm, °C, mg/dL). Convert only where a
  person reads or types a value.
- **Units come first.** They help people now and need little of the language
  work.
- **One unit choice per quantity**, saved on the account, not one "imperial"
  switch.
- **Languages use a small catalog of our own** (JSON files with message ids),
  with `golang.org/x/text` for language matching and plural rules.
- **The API and the exports do not change.** Their field names carry the unit.

## How it works today

This was read from the code, not tried in a browser.

- There is no language or unit setting. `base.html` says `lang="en"` and nothing
  reads `Accept-Language`.
- Units are part of the field name (`weight_kg`, `height_cm`, `temperature_c`,
  `blood_glucose_mg_dl`) and of the label tables in
  [`forms.go`](../../pkg/frontend/forms.go),
  [`estimate.go`](../../pkg/estimate/estimate.go) and
  [`measuretypes.go`](../../pkg/models/measuretypes.go). Some templates also
  write `kg` or `cm` themselves.
- Values are formatted with `fmt.Sprintf` and `strconv.FormatFloat` in many
  places: tables, tiles, chart ticks and tooltips
  ([`overview.go`](../../pkg/frontend/overview.go)), ECG and heart pages, the
  Scales pages and the smoother's explanation
  ([`handlers_estimates.go`](../../pkg/frontend/handlers_estimates.go)).
- Dates are mostly ISO (`2006-01-02 15:04`) in the user's time zone. Device
  notices use `2 Jan, 15:04`, with English month names.
- Scan and reading forms use `type="number"` inputs.
  [`parseMeasures`](../../pkg/frontend/forms.go) also turns every comma into a
  dot, so a typed `1,234` in a text value means 1.234.
- Height is parsed by the **backend**
  ([`internal_security.go`](../../pkg/backend/main/internal_security.go)), the
  scan and reading values by the frontend.
- A scan or reading cannot be edited, only added and deleted. Values that are
  edited and saved again include the height and a scale slot's reference weight.
- [`measure.js`](../../pkg/frontend/static/measure.js) calculates suggestions
  (fat mass from weight and fat %) from whatever numbers are in the form.
- The Strength Level worker sends `bodyweight` as kilograms rounded to one
  decimal ([`client.go`](../../pkg/workers/strengthlevel/client.go)).
- We found nothing in the scale protocol code or the
  [YOW design](12-yow-design.md) that tells a scale which unit to show. The
  `unit` in Withings data is a power of ten, not a unit of measure.
- YOW offers kg, lb and stone, and English and German
  ([parity table](17-yow-feature-parity.md)).

### How much text there is

These are rough counts by script, meant to show the size only.

| Where | Amount |
| --- | --- |
| Templates | about 1,300 text fragments, 8,000 words |
| of which admin pages (incl. scale setup and Withings model) | about 3,500 words |
| of which terms and privacy | about 1,700 words |
| Backend Go | about 200 English sentences |
| Frontend Go | about 40 sentences, plus labels |
| `device-setup.js` | about 80 strings |
| User guide, all docs | about 12,000 and 117,000 words |

About 160 test lines, in about 30 test files, compare against English
text. Keeping the English output byte for byte keeps them valid.

## Units

### Which units

| Quantity | Stored | Choices | Shown with |
| --- | --- | --- | --- |
| Body weight | kg | kg, lb, st + lb | kg 1 decimal, lb 1, st + lb 1 |
| Body masses (fat, lean, bone, muscle, water, VAT) | kg | follows weight; stone users get lb | as today, 1 or 2 |
| Height | cm | cm, ft + in | cm 1, inches 1 |
| Temperature | °C | °C, °F | 1 |
| Blood glucose | mg/dL | mg/dL, mmol/L | 0 and 1 |
| Blood pressure | mmHg | mmHg only | 0 |

Unchanged: percentages, BMI, FMI, LMI and FFMI (kg/m²), BMD (g/cm²), pulse,
pulse wave velocity (m/s), VO2 max, impedance and the scores.

Stone is used for body weight only. "Fat mass 2 st 3 lb" and a change of
"0 st 1 lb" are hard to read.

The defaults are what people see today: kg, cm, °C, mg/dL.

### Constants and rounding

| Conversion | Value |
| --- | --- |
| 1 lb | 0.45359237 kg (exact) |
| 1 st | 14 lb |
| 1 in | 2.54 cm (exact); 1 ft is 12 in |
| °F | °C × 9 / 5 + 32 |
| glucose mmol/L | mg/dL / 18.016 |

Rules, each with a test:

- **Convert first, round last.** Never round a stored value to fit a display.
- **Differences are not values.** A change or a standard deviation of a
  temperature is multiplied by 9/5 only, without the 32. Tiles, chart bands,
  `±` and "in 30 days" texts all need this.
- **Round before splitting.** Round the total pounds or inches, then split, so
  "11 st 14.0 lb" and "5 ft 12 in" cannot appear.
- **An untouched field keeps its stored value.** 180 cm shows as 5 ft 10.9 in,
  which reads back as 180.09 cm. Send the shown text in a hidden field; if the
  input still equals it, the handler keeps the stored number.
- Entry keeps full precision: `180 lb` is stored as 81.6466266 kg and shows as
  180.0 again.
- Calculations (estimates, Kalman smoother, Withings model) stay in SI.

### Entry

- Stone and feet use two inputs (`weight_st` and `weight_lb`, `height_ft` and
  `height_in`). An empty second part counts as 0.
- Every other field keeps its name (`weight_kg`), and the form sends a hidden
  `units` value that says what was typed. A form opened before the setting
  changed is then still read correctly.
- The scan form gets its own "Units on this report" choice, preset from the
  setting. A scan sheet does not have to use the person's daily units.
- `measure.js` must add up the two stone inputs before it calculates, and write
  suggestions back in the same shape.
- Range checks stay in the backend, in SI. A message that names a limit
  ("between 50 and 280 cm") needs an error code so that the frontend can say it
  in the user's unit. This is the first use of the codes described below.

### Where the code goes

A new package `pkg/shared/units`: pure functions that convert, format and parse,
with no dependencies. The frontend uses it for pages and forms. The backend
uses it only where it writes sentences that contain a value. The body service,
the workers and the API do not use it.

Charts convert their points before drawing, so ticks are round numbers in the
chosen unit.

### API, export and other systems

- `/api/v1` and the exports stay in SI. A script must not get other numbers
  because someone changed a setting. The field names already say the unit.
- The profile export includes the preference, and the API may show it.
- Strength Level keeps getting kg. Before release, check what an account set to
  lb does with it. This was not verified.
- A YOW or Withings scale shows its own unit. Whether it follows a setting we
  could send was not found. Test on hardware before promising anything.

## Languages

### Options

| Option | For | Against |
| --- | --- | --- |
| `golang.org/x/text/message` | from the Go team, plural rules, number formats | English format strings are the keys; its extraction pipeline is marked as under development |
| [go-i18n](https://github.com/nicksnyder/go-i18n) v2 | maintained, CLDR plurals, JSON/TOML/YAML | a new dependency with format parsers we would not need |
| [gotext](https://github.com/leonelquinteros/gotext) (PO files) | familiar to translators, core has no dependencies per its README | a new dependency; plural rules come from each file; `go.mod` not checked |
| Own catalog plus `x/text` | small, ids, tests in our hands | we write and keep about a few hundred lines |

**Recommended: the own catalog.** `golang.org/x/text` is already in `go.mod` as
an indirect dependency. We would use `x/text/language` to match
`Accept-Language` and `x/text/feature/plural` for plural forms. One source says
its CLDR tables are old (version 32; not checked in the source). Check the
plural forms of each language we add. If the own code grows, go-i18n is the
fallback, so the files follow its JSON shape.

It lives in `pkg/shared/i18n`, with `en.json` and one file per language,
embedded. The current boundary rules in
[`AGENTS.md`](../../AGENTS.md) do not forbid `x/text`; the tests still have to
confirm it.

```json
{
  "scan.saved": { "other": "Scan saved." },
  "import.readings": {
    "one": "Imported {count} reading.",
    "other": "Imported {count} readings."
  }
}
```

### Message ids, not English keys

Use ids (`settings.height.label`). Correcting an English typo then does not
drop every translation, and two meanings of one word ("Scale") stay apart.
Placeholders are named (`{count}`), so a translator may reorder them. Never
build a sentence from parts; write one message per sentence.

### Who translates what

The frontend translates, because it knows the request. The backend sends
**codes and values**, not translated text.

| Text | Change |
| --- | --- |
| Templates and frontend Go | `t "id"` |
| Labels (fields, measure types, methods, phases) | look up by the key they already have; keep the English label for the API |
| Backend errors | `apiclient.Error` gains `message_id` and `args`; `Message` stays English and is the fallback |
| Flash messages (`?msg=`) | carry id and arguments; the signature covers both |
| Sign-in outcomes, integration states, job results | same id and arguments |
| Stored texts (device notices, sync summaries) | new rows store id and arguments; old rows stay English |
| Audit log | translate the action label; details stay as stored |
| Public API errors, logs, CLI | stay English |
| Text from Withings, a sign-in provider or the bridge | shown as received |

Status codes and `apiclient` error codes do not change.

In a split deployment, web and api can run different versions for a moment. An
unknown id falls back to the English `Message`.

### Choosing the language

1. The account setting, when signed in.
2. A `lang` cookie, set by a small chooser in the footer.
3. `Accept-Language`.
4. English.

`<html lang>` follows the choice. Pages are already `no-store`, so no cache can
serve one person's language to another. The privacy page must mention the new
cookie.

The frontend parses its templates once at start. Parse one set per language,
each with its own `t` function, so that rendering stays as cheap as today.

Sentences that contain links (the terms, help texts) use placeholders such as
`{link}...{/link}`. The helper escapes the text and inserts the tags itself.
Translation files never contain HTML.

### Dates and numbers

- Keep ISO dates and the 24-hour clock in all languages at first. It avoids
  month names and day/month confusion. Notices move from `2 Jan` to ISO.
- Browser date inputs already follow the browser's own locale.
- A decimal comma follows the language for **output** only. Input accepts both
  `,` and `.`, and refuses thousands separators, with a clear message, when both
  appear.
- Change the number inputs to `type="text" inputmode="decimal"`. With
  `type="number"` the handling of a comma depends on the browser's locale (from
  web reports, not tested here). `measure.js` must then accept a comma too.
- SVG paths and CSS values are never localised.

### JavaScript under the security policy

`script-src 'self'` allows no inline script. The page puts the strings for
`device-setup.js` and `passkey.js` into `data-` attributes or a hidden
`<template>`, filled by `t`. The script reads them from there. It does not need
its own catalog files.

### Mail, documentation and legal text

- The backend writes the mails ([`reset.go`](../../pkg/backend/main/reset.go)),
  so it uses the catalog with the recipient's saved language. The mail worker
  only sends.
- The in-app docs stay in English. Translating 117,000 words cannot be kept
  true. A user guide in a second language can come later, as
  `docs/user-<lang>/`, only with someone who maintains it. `{{help}}` then falls
  back to English.
- Terms and privacy stay in English until a person has reviewed a translation.
  A translated page says that the English text applies.

### Right to left

No right-to-left language at first. New CSS should use logical properties
(`margin-inline-start`), so that adding `dir="rtl"` later is not a rewrite.
Charts would keep time running left to right.

### Translations and keeping them complete

Translators edit the JSON files in pull requests. A web tool such as Weblate can
come when there are more than one or two languages; whether it reads our files
as they are must be tried first.

Tests:

- every id used in a template or in Go exists in `en.json`, and no id is unused;
- every language has only known ids, the same placeholders as English and the
  plural forms its language needs;
- a language listed as **complete** has every id. Others may be partial and fall
  back to English, so a feature is not blocked by a missing translation;
- a **pseudo language** (for example `[Šçåñ šåvéð.]`) renders the main pages,
  and the test reports visible text that is still plain English;
- English pages read the same as before.

The coverage rule (100 % merged) applies to the new packages as usual. Keep
lookup and formatting free of branches that no test can reach.

## Settings and storage

A card "Units and language" on the profile settings. Store the choices on the
user in the main store (not secret, not sealed) through a new numbered
migration for SQLite and PostgreSQL, using the next free number at that time.
An empty column means the default. `db copy` and the profile export must carry
them.

## Phases

Each phase ships on its own.

| # | Phase | Files mainly touched | Tests |
| --- | --- | --- | --- |
| 1 | Weight, masses and height: setting, display, entry, decimal comma | new `pkg/shared/units`; migration, `pkg/models`, `pkg/store`; settings and backend profile code; `forms.go`, `overview.go`, the measure, estimates and device handlers; templates; `measure.js`; scale slot weights | conversion and round trip; height unchanged on save; defaults give today's pages |
| 2 | Temperature and glucose | measurement handlers, `heart_charts.go`, detail pages | differences in °F; chart axes |
| 3 | Catalog and English extraction, a few pages at a time; no new language visible | new `pkg/shared/i18n`; `server.go`, `frontend.go`, templates, frontend Go | catalog checks; pseudo language; existing tests unchanged |
| 4 | Codes from the backend: errors, flashes, notices, mail | `apiclient`, `pkg/backend/main`, frontend error rendering, maybe a migration for notices | old `Message` still set; split test run |
| 5 | First second language, the chooser, decimal comma output, JavaScript strings; admin pages may stay English | language file, footer, static files, privacy page | completeness; language order |
| 6 | Optional: user guide, legal text, more languages | `docs/`, `tools/docsgen` | docs links |

Update the [user guide](../user/01-using-the-app.md) with each phase and run
`go generate ./pkg/frontend`. Phases 1, 3 and 4 need the plain, split and
PostgreSQL test runs.

The [UI structure plan](15-ui-structure-plan.md) rewrites many of the same
templates. Do its navigation and page splits **before phase 3**, so strings are
extracted once. Phases 1 and 2 do not have to wait.

## Not covered

- Currencies, other calendars and translating user content.
- A time-format or date-format setting.
- Verified behaviour of browsers, scales or Strength Level.

## Open questions

| # | Question | Recommended answer |
| --- | --- | --- |
| 1 | Which second language? | One that a maintainer reads well. German would match YOW. |
| 2 | Separate choices per quantity, or one "imperial" switch? | Separate, with two preset buttons (metric, US). People mix them. |
| 3 | Guess units from the browser language? | No. `en` says little about units. Ask on the profile, default metric. |
| 4 | Offer kPa for blood pressure? | Not until someone asks. |
| 5 | Should the API offer converted values? | No. |
| 6 | Translate the admin pages? | Extract them with the rest, translate them last. |
| 7 | May a release ship a partly translated language? | Only if marked as beta in the chooser. |
| 8 | Localised dates later? | Wait for requests; then a setting, not a guess. |
| 9 | Household members with different units on one scale page? | The viewer's units. |

## Sources

- [`x/text` message](https://pkg.go.dev/golang.org/x/text/message),
  [plural](https://pkg.go.dev/golang.org/x/text/feature/plural) and
  [pipeline source](https://github.com/golang/text/blob/master/message/pipeline/pipeline.go)
- [go-i18n releases](https://github.com/nicksnyder/go-i18n/releases)
- [gotext](https://github.com/leonelquinteros/gotext)
