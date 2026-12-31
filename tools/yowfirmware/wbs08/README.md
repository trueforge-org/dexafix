# WBS08 3201 owner-host module

This directory builds the code that the DexaFix recipe `WBS08/3201/df2` injects into
the stock Body Scan (WBS08) 3201 application. It adds WPP command `0x170` and makes
the firmware's in-code host builder and URL scheme use the stored owner host and
transport. The result reports version 3202 and expands the application by 4096 bytes.

The design, hook addresses, storage records and unverified points are in
[stock TLS verification](../../../docs/developer/31-stock-tls-verification.md#wbs08-body-scan-stock-3201);
the patcher and recipe format are in
[YOW firmware patching](../../../docs/developer/22-yow-firmware-patching.md).

## Files

| File | Contents |
| --- | --- |
| `owner_host.c` | Host-name validation, DBLIB owner and staging records, the `0x170` operations, the WPP reply callback, the host-builder hook and the restricted-gate check. |
| `hooks.S` | Thumb entry points: the WPP dispatcher hook, the restricted-gate wrapper, the URL-scheme hook. |
| `link.ld` | Links the module at `0xcd2f4`, the start of the 4096-byte expansion; the last four bytes of the expansion are the version word, leaving 4092 bytes for the module. |
| `build.sh` | Compiles and links `owner_host.bin` and `owner_host.elf`, checks the size and prints the hook symbols. |
| `make_recipe.py` | Reads the stock image and the linked module, reads hook addresses from the ELF with `arm-none-eabi-nm`, builds the expanded image and writes `pkg/recipes/WBS08/3201/df2.json`. |

The `.o`, `.elf` and `.bin` files are build outputs and are ignored by git.

## Build and regenerate the recipe

Requirements: `arm-none-eabi-gcc`, `arm-none-eabi-ld`, `arm-none-eabi-objcopy`,
`arm-none-eabi-nm` and Python 3. By default the script reads the stock image from
`docs/research/firmware-analysis/wbs08/3201/wbs08_3201_stock.bin` (ignored by git,
like the other stock images); pass another path as its argument if it is elsewhere.

From the repository root:

```bash
sh tools/yowfirmware/wbs08/build.sh
python3 tools/yowfirmware/wbs08/make_recipe.py [STOCK_IMAGE]
```

`make_recipe.py` prints the output size, SHA-256, write count and module size. The
current result is 1,329,988 bytes, SHA-256
`90331e2ecefc71d2a730c2a2d1c1a530fe2970ab7e5fee06824d1ff77602af58`, 21 writes and
1608 module bytes. It fails if the assembled image differs from the declared writes.

## Check the patched image

```bash
go run ./tools/yowfirmware patch --model WBS08 --recipe 3201/df2 \
  --stock docs/research/firmware-analysis/wbs08/3201/wbs08_3201_stock.bin \
  --out /tmp/wbs08_df2.bin
go run ./tools/yowfirmware inspect --model WBS08 /tmp/wbs08_df2.bin
```

The inspect output reports version 3202, bootloader 12 and release status `candidate`.
Nothing here has been run on a real Body Scan.
