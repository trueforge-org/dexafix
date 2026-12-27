# 12 — User recognition and roster

A Body scale is multi-user: it weighs whoever steps on and must attribute the
reading to one of the household members fetched from the cloud. App addresses =
file offset + 0x4000; all strings **observed**, logic **inferred** (stripped).

## The roster (DBLIB_IE_USERS)

The user list comes from the cloud `action=getforscale` and is persisted as the
`DBLIB_IE_USERS` info-element in external flash (`04`, `07`):

- `[WS] %d user(s) parsed` (@0x7c52f), `[WS] Adding DBLIB_IE_USERS` (@0x7c5a1),
  `[WS] Change in DBLIB_IE_USERS` / `No change` (@0x7c547/0x7c566).
- Per-user packed struct logged by `[USLIB]  userstr %s :  %d %d %d %d`
  (@0x7cbfa) and `[USLIB]  idx %s :  %d %d` (@0x7cbe0).
- Capacity guard: `[WSLIB] Error Max User reached!!` (@0x7cbda),
  `[USLIB] Warning no more allocation to prevent memory leak !!!` (@0x7cac6).
- Roster fields parsed (JSON from `getforscale`): `"],"version":%ld,"userid":%ld,`
  (@0x7c136), `birth_date:` / `Birthday : %d/%d` (@0x7ca93), `<screen_conf> *
  CONFIG_MODULE_WSOBJECT_USERS_SCREENCONF` (@0x7cdd2), `<weighttrend> *
  …WEIGHTTREND` (@0x7ce6f). Gender/height feed the body-composition `calc` (`10`).

## Measurement counts and storage (observed)

`[USLIB]` manages per-user measurement records in `raw_data`:

- `[USLIB] GET MEASURE COUNT` (@0x7d138), `[USLIB] Measure Stored` /
  `Measure Replaced` / `Overflow while storing Measure` (@0x7cb8d/0x7cb4e/0x7cb27),
  with `timestamp=%ld, nbid=%d, user_id=%d`.
- `[USLIB] Date < PRODUCT_LAUNCH_DATE` (@0x7cb04) — a sanity floor on timestamps
  (readings before the product launch are rejected).
- `[USLIB] %d measure(s) flushed` / `%d event(s) flushed` — upload/flush to cloud.

## Attribution logic (observed strings, inferred algorithm)

When a weight is captured, `init_and_handle_users` (@0x779a3) decides who it
belongs to:

- `[HANDLE_USERS] No user` (@0x779b9), `nb_user %d %d %d %d` (@0x779d1).
- `[WEIGHT MEASUREMENT] Multiple users (%d) for measure ... Abording bmi
  computation` (@0x7735a) — when it cannot disambiguate, it skips BMI.
- `[WEIGHT MEASUREMENT] measure assigned to one user..but Cannot find him`
  (@0x773ad), `[WEIGHT] measure assigned to two/three users..but Cannot find
  them` (@0x773f5/0x77479).
- Disambiguation by last weight: `[WEIGHT] Choosing between %3s and %3s`
  (@0x77433) and `… %3s / %3s and %3s` (@0x774b9) — the firmware picks among 2–3
  candidate users (the `%3s` are 3-char user initials/short names) by nearest
  previous weight. `[USLIB] <%s> (%d) Weight <%d.%.3d> Delta <%d.%.3d>` (@0x7cc29)
  logs the per-candidate weight delta used for the choice.

The exact scoring (weight delta thresholds, trend weighting) is **not traced**
(stripped) — **inferred** from the log strings only. The shared-scale /
unassigned-weigh-in concept that DexaFix models cloud-side corresponds here to the
"Multiple users … Aborting bmi" and "Cannot find him" branches: the firmware
captures the raw weight and defers full attribution/BMI when ambiguous.

## Account vs profile

This firmware predates nothing relevant to the account/profile split, which is a
DexaFix server concept; the scale only knows the roster `userid`s returned by
`getforscale` and stores measurements against them. `anniversaire !` (@0x77b60,
French "birthday") and `birthday!` (@0x77b1d) are UI/greeting strings tied to the
stored birth date.
