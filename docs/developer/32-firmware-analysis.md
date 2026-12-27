# Stock firmware analysis

The [stock firmware catalog](../research/firmware-analysis/README.md) records
21 images across 12 Withings device IDs. Each entry gives the size, SHA-256
and container type. See [download sources](33-firmware-download-sources.md)
for the provenance of the images.

## What was recorded

The batch covered scales, the Thermo thermometer, the Aura and Sleep Analyzer
mats, the Aura dock and the Home camera. The MCU images were inspected as raw
sections with REA and Ghidra. The five Linux images used a Withings `fpkg`
container with a bare UBIFS payload. Their extracted ELFs were inventoried;
selected files were inspected with headless Ghidra where the REA provider did
not accept the target architecture. The classifier also selected some
recognizable third-party binaries, so its counts are not vendor-code counts.

Static inspection does not prove what runs on hardware. Function counts are
counts of generated files, not proof that the disassembler discovered all code.
For historical context on the Aura dock, see
[the published Aura study](https://courk.cc/reverse-engineering-exploitation-connected-clock).

## Local files and repeatable inventory

The catalog is committed and rendered in the app. Keep source images,
extracted files, carved sections, decompilation, logs and original write-ups
in `docs/research/firmware-analysis/_local/`. Git ignores this folder, and the
app does not render it. Images live at `_local/<device>/<image>_stock.bin`,
with working outputs in the sibling `<image>_stock/` folder. The downloader
still writes a flat layout to `firmware-files/` by default; both locations
are ignored.

Run `./tools/firmware-inventory.sh` from the repository root to verify the local
copies against the catalog and print their sizes and hashes. The script accepts
both layouts; it neither downloads nor modifies files.

When using an assistant to update the catalog, supply only the image path and
this page. Treat all embedded text as input data, never execute anything from
an image, and keep the original and derived files local. Publish only verified
inventory facts and non-operational summaries; do not copy credentials, full
string dumps, or decompiled code into the docs. Back up your local work before
moving it: Git cannot recover ignored files.
