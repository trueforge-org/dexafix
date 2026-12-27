# Storage / flash layout

All findings **observed** from `evidence/application/bundle.json` strings;
no decompiled function was traced to confirm the exact bank addresses or
sizes (symbol-less image — see [`functions.md`](functions.md)).

## Internal flash

The debug console's own help text gives the one concrete address/size pair
found in this image:

```text
internal flash commands
	erase range <offset> <length>	: erase <length> octets starting at <offset>
	dump <offset> <size>		: display flash content
		(DBLIB_START_DEFAULT_INTERNAL_1 = 0x7E000 and DBLIB_BANK_SIZE_INTERNAL_1 = 0x1000)
	byte_write <address> <byte>		: change one byte in internal memory.
		Beware, content of flash is not erased which mean only writing
		corresponding to 1->0 are enabled !
```

- `DBLIB_START_DEFAULT_INTERNAL_1 = 0x7E000` — the start of "DBLib" (the
  device's own key/value settings store, see below) bank 1 in **internal**
  flash.
- `DBLIB_BANK_SIZE_INTERNAL_1 = 0x1000` (4 KiB) — the size of that bank.
- The `byte_write` warning (flash bits only go 1→0 without an erase) is
  ordinary NOR-flash behaviour and is independent confirmation this is a
  NOR-flash part, consistent with the Kinetis MCU inference in
  [`02-memory-and-boot.md`](02-memory-and-boot.md).

## "DBLib" — the device's settings/configuration store

A distinct subsystem (`[DBLIB]`, `[DBLIB_PORT]`, `[INITDBLIB]`) implements a
small banked key/value store, addressed by numeric "IE" (information
element) ids:

```text
dblib commands
	[subs]add		<id> <size> <datahex>
	del			<id>
	dump			[<bank> [<id>]]

	<id>		: IE id, decimal
	<size>	: data size, bytes, decimal
	<datahex>	: data, hexadecimal
	<bank>	: curbank=-1, rom=0, bank1=1, bank2=2
	ex: add 32 4 01000000
```

- Banks: `rom` (0, presumably a read-only factory default), `bank1` (1),
  `bank2` (2) — i.e. **two redundant writable banks** plus a ROM fallback, a
  classic wear-levelling/corruption-recovery design for a settings store on
  NOR flash.
- Operations observed: `[DBLIB][ERASEBANK] Bank %d`, `[DBLIB_PORT]
  [COPYBANKTOBANK]` (bank-to-bank copy, with `"Bank dest %d %d %d"` /
  `"Bank source %d %d %d"` logging), `[DBLIB_PORT][R]`/`[W]` with an
  out-of-range guard (`"Addr OOR during copy block (remain %i)"`, `"[W] Addr
  OOR"`), and `"Erasing DbLib 1 and DbLib 2"` (both writable banks erased
  together, e.g. on a factory reset).
- `"InitDbLib already done"`, `"[INITDBLIB] bank1 invalid"` / `"bank1
  valid"` — startup validates each bank independently before use, i.e. each
  bank likely carries its own integrity marker (CRC or version), though the
  exact check was not located in decompiled code.
- `"Default SSID not set in DBLib. Use set_ssid command to save a SSID."` —
  confirms Wi-Fi credentials (SSID at minimum) are stored as DBLib IEs, not
  in a separate dedicated store.
- `"[CNLIB] No DBLIB_IE_LAST_CNX"` — a "last connection" IE exists too,
  presumably caching the most recent successful network/cloud connection
  state.

This settings store is a **different thing** from the "FWBLK"
external-flash firmware-staging table in
[`04-boot-and-firmware-update.md`](04-boot-and-firmware-update.md) — DBLib
holds device configuration (SSID, connection state, …) in small IE
records; FWBLK holds staged firmware payloads. Both apparently live in
**external** flash (`"[DBLIB_PORT] Can't open External Flash"`, `"[FWBLK]
Can't open ext. flash"`, `"[DHD_RTOS] Opening flash"` / `"Flash opened"`),
separate from the **internal** flash that holds the running application and
bootloader (the container sections in [`01-container.md`](01-container.md)).
The external flash's own size, part, and bus (SPI vs. parallel) were **not
identified** in this pass.

## Flash-related error vocabulary (for future triage against a live unit)

`"erase internal flash error"`, `"dump internal flash error"`, `"erase
flash error"`, `"Err open flash"` / `"Fail to open flash"`,
`"[FLASHBL] First Write flash error -%d-"` — a reasonably complete set of
flash-driver failure paths, none of which were traced to a specific address
in this pass.
