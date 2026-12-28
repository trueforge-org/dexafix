# Wi-Fi and sleep uploads

The application contains WICED station join and scan diagnostics, DHCP
server messages and setup HTTP events. These support both station and
setup access-point modes. The cloud hostname template at `0x709cd` is
`wsm02-bs%s.withings.net`. The expansion of `%s` was not observed.
Session templates carry the firmware version, network and manufacturer
fields. Their presence does not establish a particular live request.

## What the store types mean in this build

**Type 1 carries a sleep summary. Type 4 carries detailed time-series
rows.** They are not evidence of separate pressure and audio channels.
The distinction comes from following the formatter callbacks, not just
from the order of the strings. All addresses below include the `0x4000`
application base.

| Destination | Formatter | Evidence from the formatter |
| --- | --- | --- |
| `maint`, source 1, type 1 | `0x47e08` | Loads the type 1 template at `0x47e42`, then formats start and end dates, awake time, light, deep and REM sleep and wake-up count. |
| `maint`, source 1, type 4 | `0x475d0` | Loads the type 4 template at `0x475fa` and CSV header fragments at `0x47618` and `0x47632`. Fields include user, time, stage before and after rewrite, heart and respiration medians, snoring, pressure and HRV. |
| `v2/measure`, `storewamhf` | `0x47208` | Loads the action at `0x4723c` and `byvasistas` format at `0x47284`. The format describes typed measurement groups with time-series rows. |

### How the callbacks were identified

`0x47894` passes the route and formatter to `0x47708`, which iterates
sleep records and calls `0x476cc`. That routine passes the formatter to
`0x31354`. The first pair, at `0x47910` and `0x47914`, selects the
measurement formatter and `v2/measure`. A conditional second pass uses
`0x47918` and `0x4791c` for type 4 and `maint`. Its checks include a
successful first pass and an elapsed-time threshold of 21,600 seconds.
This is not a guarantee of an upload every six hours.

Separately, `0x48214` passes the type 1 formatter and `maint` to
`0x31354` using pointers at `0x48384` and `0x48388`. It also has a
`v2/activity` path with a different formatter (`0x47a64`).

The formatter pointers have the Thumb bit set. The saved function list
misses these entry points. The associations above use the pointer words
and PC-relative loads in the application bytes. Searching only the saved
pseudocode for template names would miss all three. This establishes code
paths, not the contents of a captured session or which options are enabled.

## From a local record to an upload

The firmware calls a timestamped record a *vasistas*. The live path at
`0x307cc` reports stage, empty-record and queue-full conditions. `0x3064c`
references a move from a temporary bank to the main bank and a stage
rewrite during that move. This explains why the CSV distinguishes the
original stage from the rewritten one. The upload iterator at `0x47708`
distinguishes selection with and without `NINBED`. The application also
names separate last-sent timestamps for normal and debug records at
`0x7bfea` and `0x7c06e`.

The stored record layout is not necessarily the CSV layout. Neither a
fixed on-flash record size nor the clinical interpretation of all fields
was established. See [measurement and attribution](08-measurement-display-power.md).
