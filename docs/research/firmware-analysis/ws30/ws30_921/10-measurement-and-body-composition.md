# Measurement and body composition

All strings **observed** in `evidence/application/bundle.json`. No ADC
register address or calibration-formula constant was traced to a specific
function in this pass (symbol-less image).

## The weighing pipeline (debug console + log strings)

The engineering console's `weight` command group documents the raw signal
path directly:

```text
weight
get <mode> <samples> <nb_no_dac> <nb_dac>
convcurve <samples> <mean> [<psdelay>=0] [<pwrdelay>=0] [<nbloop>=1 <lperiod>] [<parallel>]
parallel <samples> <raw_val> (0:dac 1:no_dac) [<algo_flag> <nb_bridge> <cal_enable> (ex:50000 for 50kg)]
```

and the runtime log line:

```text
count : time : HIGHZ_Left_Br HIGHZ_Right_Br DAC_Left_Br DAC_Right_Br Weight : MA_short MA_long : Valid_pts_counter MA_taken : Arrows
```

This describes a **dual strain-gauge-bridge** scale (left/right bridges,
`Br` = bridge), sampled through a DAC-assisted ADC scheme (a DAC offsets or
compensates the bridge reading — `DAC_Left_Br`/`DAC_Right_Br` alongside a
high-impedance `HIGHZ_*` reading, which is the usual way to null a
Wheatstone-bridge load-cell reading in firmware without external
trim pots), smoothed with both a short and a long moving average
(`MA_short`, `MA_long`) and a "valid points" counter before a reading is
accepted ("Valid_pts_counter MA_taken"). "Arrows" likely refers to the
up/down stability indicator shown on the scale's own display (see
[`11-display.md`](11-display.md)).

A separate `adc`/`dac`/`multi_adc` console command family exposes the raw
converters directly (`"adc: Read adc\n\r get <adc> <channel> <pin>
[<samples>=1]"`, `"dac: Control dac\n\r init … set <value> … release"`,
`"multi_adc: Read multi_adc\n\r get <pin0a> <pin0b> <pin1a> <pin1b>
<dma_used>"`), plus a `gpio` command specifically for the DAC's own GPIO
lines (`"gpio: Set/Reset GPIO of DAC"`). The `adc max = %d -
measures_left_z = %d.%.3d - measures_right_z = %d.%.3d - weight[0] = %d"`
log line confirms the "left"/"right" naming is literally left/right load
cells (`_z` likely "zero"/offset), and that weight is computed per-cell
before being combined.

## ADC/DAC clock negotiation (`[PDB]`)

```text
[PDB] FLOAT Possible tmp_adc_freq=%d.%.3dHz tmp_dac_freq=%d.%.3dHz(presc=%d, mult=%d, mod_adc=%d.%.3d, mod_dac=%d.%.3d)
([PDB] Best choice: freq_adc=%dHz freq_dac=%dHz (presc=%d, mult=%d, mod=%d, dac_int=%d)
[PDB] Requested pdb adc_freq=%dHz, dac_freq=%dHz, for clk=%dKHz
```

`PDB` is a Kinetis-specific peripheral name (**Programmable Delay Block**,
used to trigger/synchronise ADC and DAC conversions on a timed schedule) —
this is independent corroboration of the Kinetis MCU inference in
[`02-memory-and-boot.md`](02-memory-and-boot.md), since `PDB` is not a
generic ARM or vendor-neutral peripheral name. These three strings
together describe firmware that searches a prescaler/multiplier/modulus
space to find the ADC and DAC sample-clock combination closest to a
requested frequency pair, for a given input clock (`clk=%dKHz`) — a genuine
engineering-level calibration/tuning routine, not just a fixed constant.

## Weight-to-mass conversion ("AFFINE")

```text
[AFFINE] %03.3f kg <-> %.1f adc
```

A single linear (affine) calibration log line mapping raw ADC counts to
kilograms — the simplest plausible model for a load-cell scale (gain +
offset), though the actual coefficients were not located (no constant pool
or calibration-table address was traced).

## Calibration/tolerance and factory test mode

```text
tolerance_kg=%d.%.3d
tolerance_kg[%d]=%d.%.3d
```

suggests a per-point or multi-point acceptance tolerance used during
factory calibration/test, consistent with:

```text
factory_mode
	Get current mode
factory_mode <mode>
	Set mode
	<mode>:
		0: not in factory mode
		1: weight verif
		2: emc
		3: functionnal test
```

a dedicated factory-mode console command with its own weight-verification,
EMC (electromagnetic compliance) and general functional-test sub-modes.

## Body composition

**No body-composition-specific strings** (impedance, fat %, bone mass, or
similar) were found in this image's string inventory, consistent with the
WS-30 being a **weight-only** scale (it has no bioelectrical-impedance
hardware) — this matches the AGENTS.md project description of Withings
measurement types more broadly (impedance-derived values like `hydration_kg`,
`fat_method`, etc. are properties of the *cloud-side* Withings algorithm
applied to models that *do* measure impedance, not something expected in
every scale's own firmware). Nothing in this pass contradicts that; no
counter-evidence (e.g. an impedance-driver string) was found either.
