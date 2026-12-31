# Comparison with the Body Scan 2 (WBS15), and its extra frequencies

The WBS15 (Body Scan 2) measures impedance at up to 800 kHz; the WBS08
stops at 250 kHz. This page compares the two and answers one question:
can the WBS15's additional frequencies be enabled on a WBS08?

**Short answer.** The WBS08 firmware can already drive 500 and 800 kHz:
a stock console command does it. Adding them to the normal weigh-in is a
small change, but the results are then thrown away, except for a raw log
record. Getting them to a server needs new code. They would not improve
the scale's body composition, and nobody has shown that the WBS08
hardware is accurate at these frequencies.

## Sources and evidence

- **Verified here**: read in the WBS08 3201 application (SHA-256
  `b17a5435…`), from its bytes, disassembly or pseudocode. Nothing was
  run on a scale.
- **Study**: reported by
  [rworne's comparison](https://github.com/rworne/withings-ble-protocol-study/blob/main/docs/WBS08_VS_WBS15_COMPARISON.md),
  read on 2026-12-31. We have no WBS15 image, so **every statement about
  the WBS15 on this page is the study's**, and none was checked.

Function names are addresses at the `0x4000` base. Data and string
offsets are relative to the application section.

## The two models

| Topic | WBS08 3201 | WBS15 1831 (study) | WBS08 side |
| --- | --- | --- | --- |
| Container | 44-byte preamble, 4 sections | `0x80`-byte header, 6 sections, with a boot selector and a rescue application | [verified](01-container.md) |
| Bootloader | 16 KiB, version 12 | 32 KiB, version 6 | verified |
| MCU | NXP Kinetis register addresses | STM32 | [verified](02-memory-and-boot.md#mcu-clues) |
| RAM | 256 KB | 256 KB | verified; the study says 192 KB, see below |
| Wi-Fi radio image | SHA-256 `7287a095…` | the same bytes | verified |
| Bluetooth radio image | BCM43436S, 47,924 bytes | not in the container | verified |
| Impedance front end | MAX30009 | MAX30009 | verified |
| Frequencies in a weigh-in | 11, from 5 to 250 kHz | 13, from 1 to 800 kHz | verified |
| Body paths | 7 | 7, plus between the arms | verified: no such path name |
| Body-composition library | `1.6.3.0` | `1.6.4.1`; 789 of 796 constants the same | the word `0x01060300` is at `0x6583C` |
| Display | on the scale, ST7789 driver | on the handle | driver strings verified |
| Optical sensor (MAX86174), force gauge (DF880X), smart handle (WUCP) | no such strings | present | verified |
| Impedance cardiography (ICG) | no such string | present | verified |
| Wi-Fi set-up | the scale's own access point and web server | Bluetooth only | strings verified |
| TLS over Bluetooth (WPPS), `getupdate` request | no such strings | present | verified |

A missing string shows that the firmware does not name a part. It does
not prove that the part is absent.

**RAM.** The study gives the WBS08 192 KB. The initial stack word is
`0x20030000`, but the firmware's RAM starts at `0x1FFF0000`: the
start-up code copies initialised data to `0x1FFF04E8`. That is 256 KB in
one range, 192 KB of it above `0x20000000`. The study's doubt about
WBS08 buffer space for WBS15 features is therefore weaker than it looks.
How much RAM is free was not measured.

## How the WBS08 measures impedance

### The frequency tables

| Offset | Contents | Used by |
| --- | --- | --- |
| `0x8E308` | driver table, 16 words in Hz: 10k, 20k, 40k, 50k, 100k, 200k, 5k, 6.25k, 70k, 150k, 250k, **500k**, **800k**, 30k, 48k, 248k | `FUN_0004CA30`, which turns an index (0 to 15) into Hz |
| `0xC905C` | sweep, 11 half-words, indices into the driver table: 6, 3, 10, 7, 0, 1, 13, 2, 4, 9, 5 | `FUN_00012678`, from RAM at `0x1FFF0C98` |
| `0xC8A00` | the same 11 frequencies in Hz: 5k, 50k, 250k, 6.25k, 10k, 20k, 30k, 40k, 100k, 150k, 200k | `FUN_00012678`, from RAM at `0x1FFF063C`, for the log and one comparison |
| `0x8CB68` | console loop, 11 words in Hz: 5k, 50k, 100k, 150k, 200k, 250k, **400k, 500k, 600k, 700k, 800k** | the `bia_loop` command |

The driver table and the sweep in Hz match the study. It does not mention
the console table.
**1 kHz is in none of them.** The study calls 1, 500 and 800 kHz alike
"a software/config change", but its own copy of the driver table has no
1 kHz either.

### The sweep

`FUN_00012678` measures 11 frequencies over 7 paths, 77 measurements in
all. The paths, in order, are between the legs, right body, right arm,
right leg, left body, left arm and left leg.

Each measurement goes through `FUN_0004CAF4` to `FUN_00033EE4`, which:

1. calibrates the frequency against a resistor, unless it is one of the
   last four calibrated (`FUN_00033C7C`);
2. sets the clocks (`FUN_00032974`);
3. measures with a high and a low current, and reports an error if the
   two differ by more than 20 per mille;
4. writes a 48-byte raw record, type `0xAC`, whatever the result.

### Only four frequencies are kept

`FUN_00078EAA` tests the driver index against the constant `0xC4C8`.
Only these pass: 5, 6.25, 48, 50, 248 and 250 kHz. (48 and 248 kHz are
stand-ins, used after ten noisy attempts at 50 or 250 kHz.)

For the other seven frequencies the result is dropped, and an error is
ignored without a retry. So the stock WBS08 already does what the study
describes for the WBS15: it measures more than it uses.

The result buffer has room for exactly four rows:

| Offset in the weigh-in structure | Contents |
| --- | --- |
| `0x19` | magnitudes, 4 rows × 7 paths, 16-bit, in ohms |
| `0x51` | phases, 4 rows × 7 paths, 16-bit |
| `0x89` | the body-composition results start here |

| Row | Frequency | Magnitude type | Phase type |
| ---: | --- | ---: | ---: |
| 0 | 5 kHz | 176 | 200 |
| 1 | 50 kHz | 177 | 202 |
| 2 | 250 kHz | 178 | 203 |
| 3 | 6.25 kHz | 189 | 201 |

`FUN_00014B18` writes the rows as type `0x89` records with these
measure types, and refuses a row above 3. The types are the ones
DexaFix already knows. The step from these records to the upload was not
traced.

Local body composition checks and reads the **magnitudes of rows 0 to 2
only**: 5, 50 and 250 kHz. In the traced functions row 3 is recorded and
not used in the calculation.

## Enabling the WBS15 frequencies

### Can the chip and driver do it?

The driver's clock search was recalculated for each frequency. It
accepts all three:

| Frequency | Driver clock | In the driver table | Remark |
| --- | --- | --- | --- |
| 500 kHz | 16.0 MHz, same as for 250 kHz | yes, index 11 | |
| 800 kHz | 25.6 MHz, same as for 50 kHz | yes, index 12 | near the driver's limit of 875 kHz |
| 1 kHz | 16.384 MHz | **no** | a table entry must be replaced, for example 70 kHz, which the sweep does not use |

The driver has no upper frequency check of its own. The published limits
of the chip disagree: the
[current datasheet](https://www.analog.com/media/en/technical-documentation/data-sheets/max30009.pdf)
appears to limit sine current drive to 500 kHz, while
[another copy](https://www.farnell.com/datasheets/3789940.pdf) gives
806 kHz. This comes from search extracts; read the datasheet before you
rely on 800 kHz.

### The options

| Option | Change | What you get |
| --- | --- | --- |
| A. Console | none | 500 and 800 kHz readings in the shell log |
| B. Swap sweep entries | two indices in the sweep table (11 and 12 for two dropped frequencies), and their Hz values | raw `0xAC` records only |
| C. Use row 3 | sweep index and the `0xC4C8` constant | one new frequency per path, **recorded as 6.25 kHz** |
| D. Four rows plus new ones | larger structure, loop, types and record code | a proper implementation |

**A. Console.** `max30009 bia_loop` without arguments runs its table 10
times, including 500 and 800 kHz. `bia_loop <repeats> <Hz> ...` takes any
frequencies, so it also reaches 1 kHz: that path does not use the driver
table. (Another command, with a `sine_khz` argument, names only 5, 6.25,
50, 100, 200 and 250 kHz as valid: help text at `0xB916D`.) It needs
access to the [UART
shell](11-display-recognition-console-power.md#console-and-plugins).

**B. Swap entries.** This is the smallest change, in data only, and it
matches what the study says the stock WBS15 does. Seven entries (10k,
20k, 30k, 40k, 100k, 150k and 200k) can be replaced without touching a
kept value. The raw record passes a run-time gate in `FUN_00038CE8`; how
that is switched on, and where the record goes, was not traced. The
study says that on the WBS15 it leaves the scale only with a debug-mask
bit set.

**C. Use row 3.** The value would be recorded under type 189, which means
6.25 kHz. A server, DexaFix included, would store wrong data under a
valid name. **Do not do this** without a type of its own.

**D. Proper support.** Setting more bits in `0xC4C8` is not enough and is
harmful: the row number is the position in the sweep, so rows 4 to 10
would write past the buffer, over the phases and the body-composition
results. A longer sweep must also move both sweep tables, which have
other data right behind them, and change the loop limit of 11. The
measure types for the new frequencies are unknown; the study found none
in the WBS15's exports.

### What it would not give

- **No better body composition.** The WBS08 library takes 5, 50 and
  250 kHz. The study finds the same three inputs in the WBS15.
- **No spectroscopy.** Neither firmware is known to fit a fluid model to
  the sweep. That would have to be built outside the scale.

### Risks

- **Accuracy.** Cable, electrode and switch capacitance matters more at
  higher frequencies. The chip calibrates against a resistor inside the
  scale, which does not correct the path through the electrodes. The
  stock code has correction factors per path for 5, 50 and 250 kHz only
  (`0.885` to `1.05`); every other frequency gets `1.0`.
- **Current through a person.** The drive current for these frequencies
  was not traced. Limits for current through the body are stricter at
  low frequencies, so 1 kHz needs its own check. Use test loads, not
  people, until the current has been measured.
- **Time.** A replaced entry costs about the same as before. An added one
  costs a calibration and 7 measurements. The sweep stops after 80
  retries in total, but only the kept frequencies retry.
- **Flashing.** Options B to D need a modified image, with the usual risk
  of a scale that no longer starts.

### Before anyone builds it

1. Connect known resistor-capacitor loads in place of a body, with
   values across the range of arms, legs and the whole body.
2. Run option A at 5, 50, 250, 500 and 800 kHz, and then at 1 kHz.
3. Compare magnitude and phase with the calculated values, and measure
   the current at each frequency.
4. Go on only if the error at 500 and 800 kHz is known and stable. If it
   is not, no firmware change helps.

**Verdict.** Technically possible, and testable today without flashing.
As a feature it is not worth a recipe yet: the easy change yields only
raw records, and the useful one is new firmware code for data that no
known calculation uses. DexaFix has no recipe for it.

## Open questions

- The accuracy and drive current of the WBS08 above 250 kHz and at
  1 kHz.
- How the raw `0xAC` records are switched on and read out on the WBS08.
- The path from the type `0x89` records to the upload request.
- Whether the WBS08's switches can connect both arms, for the WBS15's
  extra path.

[Back to the WBS08 3201 index](README.md).
