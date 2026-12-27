# User recognition

All strings **observed** in `evidence/application/bundle.json`.

## `[CM]` — likely a user/connection-management module

```text
[CM] Fail to alloc user
nb_user %d
Erase all user settings...
```

`[CM]` allocates per-user records from a pool (failure path logged
explicitly) and tracks a user count (`nb_user %d`). A console-level "erase
all user settings" operation exists (likely a factory-reset path), though
the specific console command that triggers it was not identified by name
(it may be the same path the `factory_mode`/`perso` commands expose — see
[`10-measurement-and-body-composition.md`](10-measurement-and-body-composition.md)
and [`13-uart-console.md`](13-uart-console.md)). What `CM` expands to
(**C**onnection **M**anager vs. a user/**C**ontact **M**anagement module)
was **not determined** — both expansions are plausible given the strings
that reference it, and no decompiled function was traced to disambiguate.

## Screen-level user branching

The screen manager (see [`11-display.md`](11-display.md)) explicitly
branches on how many users are configured before it can decide what to
show on the weighing screen:

```text
[SCREEN] Get user param
[SCREEN] one user
[SCREEN] More/less than one user
```

This is consistent with a **recognition-by-selection** model rather than
automatic recognition from the weight signal itself: with exactly one user
configured the scale can show that user's data directly; with more than one
it needs another step (not identified in this pass — e.g. a button press to
cycle users, or recognition by approximate weight match) to know whose
measurement this is. **No impedance-based or weight-pattern-based
auto-recognition algorithm was found** in this image's strings (consistent
with the WS-30 being weight-only — see
[`10-measurement-and-body-composition.md`](10-measurement-and-body-composition.md)).

## Cloud-side roster

`pkg/withings/model/models.go`'s `RosterFeatureMask: 3` for `"WS30"` is the
only additional, cross-referenced fact available for this topic (see
[`08-withings-cloud-protocol.md`](08-withings-cloud-protocol.md) "Roster").
The firmware's own wire format for however it receives/sends its roster
over the `action=getforscale` CGI call was **not reconstructed** in this
pass — recorded as an open question.
