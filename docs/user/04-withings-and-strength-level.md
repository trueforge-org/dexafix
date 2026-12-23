# Withings and Strength Level

## Withings {#withings}

Each user links their own Withings account. Body composition values are stored
as scale readings with the source `withings`, in the athlete mode Withings
selected for them (see [Athlete mode](03-estimates.md#athlete-mode)), else your
default. Every other value Withings measures is stored as a
[measurement](06-scans-and-readings.md#measurements). An administrator sets Withings up first: see
[Withings application](../admin/09-the-admin-page.md#withings-app) and
[Withings workers and automatic imports](../admin/09-the-admin-page.md#withings-workers).

A scale can instead run YOW firmware and send its weigh-ins straight to DexaFix: see
[Shared scales that run YOW firmware](07-yow-scales.md). Such a scale no longer syncs to Withings, so it uses one way or the other.

### Connecting and importing {#withings-import}

1. Under **+ Add data** choose **Connect Withings** and grant
   access. Finish within 10 minutes, the lifetime of the connection state.
2. Choose **Sync all history**. It fetches the whole history.

Connecting works only when the administrator has set the client id, secret and
redirect URL; until then Add data shows Withings as not set up. Talking to
Withings is a job for a worker, so imports wait while no worker runs. Automatic
imports are off until an administrator gives them an interval; after the number
of failed runs in a row that the administrator set, your automatic imports
pause, until you disconnect and connect Withings again or an administrator
resumes them.

Imported as scale readings: weight, fat ratio, fat mass, fat-free mass, muscle
mass, hydration, bone mass and visceral fat. Every value of every weigh-in or
measurement is also kept as a [measurement](06-scans-and-readings.md#measurements),
with the group as Withings sent it: pulse wave velocity, heart pulse, vascular
age, ECG intervals, nerve health, extra- and intracellular water, segmental
values, basal metabolic rate and metabolic age, blood pressure, temperature,
SpO2, blood glucose and urine values. Every type Withings returns is kept,
including ones it adds later and does not document; those appear under a
generic key (see [Measurements](06-scans-and-readings.md#measurements)). Heart
data from other parts of the Withings API is imported too: your ECG recordings
(the result, the heart rate and the signal), the heart rate of each day and each
night, your breathing rate in sleep and the heart rate through the day. They
are shown on the [Heart](06-scans-and-readings.md#heart-page) and
[Sleep](06-scans-and-readings.md#sleep-page) pages.
Steps, workouts and the rest of activity and sleep are not imported. The list of
your devices needs the permission `user.info`, and the daily and sleep heart
rate and the heart rate through the day need `user.activity`, besides
`user.metrics`. An account linked before a permission was asked for works as it
did and gets what that permission gives only when it is linked again: Add data
then says so, and **Reconnect Withings** sends you through Withings once more
without losing anything.
Measurements Withings marks as possibly belonging
to someone else (for example a guest) are ignored. Days are calendar days in
your [time zone](01-using-the-app.md#time-zone).

To get measurements for the time before this was added, run **Sync all
history** once more: it fetches the whole history again.

**Reconnect Withings** (Add data, while connected) sends you through Withings'
consent again and replaces the stored tokens, for example to give the
permissions that were added later. Everything imported stays.

**Disconnect Withings** forgets your tokens. Imported readings are kept.

### Bulk import

**Sync all history** fetches the whole history. Each day is handled by what
is already stored:

| Day has                | What happens                                                                                          |
| ---------------------- | ----------------------------------------------------------------------------------------------------- |
| No readings            | Imported first.                                                                                       |
| Withings readings only | Changed readings are updated, identical ones are left alone, new ones are added. Nothing deleted.     |
| Manual readings        | New Withings readings are skipped and the day is listed in the result. Earlier imports are refreshed. |

A manual entry is a deliberate value. Averaging it with a Withings reading of
the same weigh-in would distort the day, so bulk import leaves such days alone.

### Re-import one day

Use **↻** on a row of the estimates page, or `?day=` on the API, to re-import
one day. It replaces that day's Withings data:

- Adds the day's Withings readings, even when manual readings exist, and the
  day's other Withings measurements.
- Updates changed readings.
- Removes stored Withings readings and measurements that Withings no longer
  returns, for example after a weigh-in was deleted in the Withings app.
- Never touches manual readings.

### Withings details {#withings-details}

The Withings details page shows each measurement Withings sent, newest first: when it was taken,
its kind, method and device, every value with its name, its key and what Withings says about it
(the version of the algorithm that calculated it, the `fm` flag and the body position), and the raw
group as Withings sent it. The raw group includes the fields Withings does not document, such as
`algo` and `fm` on each value and the device model. Above the list are the devices Withings says are
linked to your account, with their battery and the dates they last connected. A device that was
unlinked stays in the list with the date it was last listed. It is meant for looking into how
Withings calculates its numbers.

To list the devices DexaFix asks Withings for one more permission when you link your account. If you
linked it before, the list stays empty until you link it again; nothing else changes.

An administrator first allows the details for your account. Then **Switch on Withings details**
under Withings on Add data turns them on, and **Open Withings details** opens the page. Switching
them off hides the page again; nothing is deleted. A page lists the latest 100 measurements of any
source, of which it shows only the Withings ones, so a page can be shorter than 100.

With the details on, an **Other** tab also appears under **Health**. It lists the measurements
that have no page of their own (for example SpO2, blood glucose, urine values and ECG intervals),
with every value, its unit and a **Delete** button. Switching the details off, or an administrator
forbidding them, removes the tab.

With the details on, you also appear on the administrator's **Withings model** page. It guesses how
Withings calculates its numbers from your own weigh-ins (never mixed with other people's), month by
month, and it shows your height, age and sex only as inputs of that guess. Switching the details off
removes you from the page at once.

## Strength Level {#strengthlevel}

Sends your estimated weight and body fat to your
[Strength Level](https://strengthlevel.com) account, so its strength standards
use your real body weight.

- **Permission:** an administrator must enable *Strength Level sync* for you on
  the Admin page ([Strength Level permissions](../admin/09-the-admin-page.md#strengthlevel-permissions)).
  Until then the card does not appear and the endpoints answer 403.
- **Login:** your Strength Level e-mail and password, stored encrypted. Only
  e-mail and password accounts work, not Google, Apple or Facebook sign-in. The
  login is tested when you save it, so a wrong password is reported at once. The
  password is never shown again. **Remove login** deletes it.
- **Single day:** the **⇪** button on a row of the Estimates page sends that day
  and replaces an entry that is already there.
- **Multi-day sync** (needs the extra *multi-day sync* permission): choose
  *Last N days* (default 90, 1 to 3650). Days missing on Strength Level are
  added. With *Also update days that already exist* ticked, days that exist
  there with other values are overwritten too. Nothing is ever deleted. It runs
  in the background, one day at a time with a short pause, so long periods take
  a while; the progress shows on the page. Only one sync per user runs at a
  time.
- **What is sent:** the daily estimate of weight and body fat, including
  interpolated and held days. Days without a weight estimate are left out.
