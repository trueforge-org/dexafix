#!/usr/bin/env python3
"""Build pkg/recipes/WBS08/3201/df1.json from the stock image.

    python3 tools/yowfirmware/wbs08/make_df1_recipe.py [STOCK_IMAGE]

df1 is the TLS-bypass-only recipe: it clears the stock server-certificate verifier
(one in-place byte) and lowers the reported application version to 101 so the A/B
bootloader, which boots the bank with the lowest valid version, selects it over a
stock bank (3201/3021). No application expansion and no injected module. The script
recomputes every container CRC and records the writes in the order patch.Apply wants
(ascending, non-overlapping). It is pure Python and needs no ARM toolchain.
"""
from __future__ import annotations

import hashlib
import json
import struct
import sys
import zlib
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
DEFAULT_STOCK = ROOT / "docs/research/firmware-analysis/wbs08/3201/wbs08_3201_stock.bin"
STOCK = Path(sys.argv[1]) if len(sys.argv) > 1 else DEFAULT_STOCK
OUT = ROOT / "pkg/recipes/WBS08/3201/df1.json"

STOCK_SHA256 = "35eb494c028cb98df81d72a12e0df1f00890d1807287b41e36993829e4e1b784"
STOCK_SIZE = 1325892
STOCK_VERSION = 3201
NEW_VERSION = 101
APP_FILE = 0x84
APP_SIZE = 0xC92F4
APP_END = APP_FILE + APP_SIZE          # 0xc9378
TLS_BYTE_AT = 0x25E3C                  # str r3 -> str r1: clears certificate verification
RUNTIME_VERSION_AT = APP_END - 4       # 0xc9374, last word of the application


def sha(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def crc(data: bytes) -> int:
    return zlib.crc32(data) & 0xFFFFFFFF


def put32(data: bytearray, at: int, value: int) -> None:
    struct.pack_into("<I", data, at, value & 0xFFFFFFFF)


def main() -> None:
    stock = STOCK.read_bytes()
    if len(stock) != STOCK_SIZE or sha(stock) != STOCK_SHA256:
        raise SystemExit("stock image is not the expected WBS08 3201 image")

    out = bytearray(stock)
    # Data changes first, so the CRCs below cover their final bytes.
    out[TLS_BYTE_AT] = 0x41
    put32(out, 0x08, NEW_VERSION)           # preamble application version
    put32(out, 0x40, NEW_VERSION)           # inner-record application version
    put32(out, RUNTIME_VERSION_AT, NEW_VERSION)  # runtime version word the probe reads

    app_crc = crc(out[APP_FILE:APP_END])
    put32(out, 0x14, app_crc)               # preamble application CRC
    put32(out, 0x3C, app_crc)               # inner-record application CRC
    put32(out, 0x28, crc(out[:0x28]))       # preamble CRC
    put32(out, 0x80, crc(out[0x2C:0x80]))   # inner-header CRC
    put32(out, len(out) - 4, crc(out[:-4])) # whole-file trailer CRC

    offsets = [0x08, 0x14, 0x28, 0x3C, 0x40, 0x80, TLS_BYTE_AT, RUNTIME_VERSION_AT, len(out) - 4]
    lengths = {TLS_BYTE_AT: 1}
    writes = []
    for off in offsets:
        length = lengths.get(off, 4)
        writes.append({
            "offset": off,
            "length": length,
            "beforeSha256": sha(bytes(stock[off:off + length])),
            "hex": bytes(out[off:off + length]).hex(),
        })

    resources = []
    for index in (1, 2, 3):
        at = 0x30 + 20 * index
        start, size, version = (struct.unpack_from("<I", stock, at + o)[0] for o in (4, 8, 16))
        resources.append({
            "index": index,
            "type": struct.unpack_from("<I", stock, at)[0] & 0xFFFF,
            "size": size,
            "version": version,
            "sha256": sha(stock[start:start + size]),
        })

    recipe = {
        "format": "DexaFix-recipe-v2",
        "id": "df1",
        "label": "DexaFix TLS bypass (df1)",
        "description": "Points a Body Scan (WBS08) at a DexaFix server over TLS. It clears the stock server-certificate verifier (ctx+0x24) so the scale accepts the DexaFix Ed25519 leaf, as YourOwnWeigh does for the WBS13, and lowers the reported application version to 101 so the A/B bootloader (which boots the bank with the lowest valid version) selects the patched bank over a stock one. One in-place TLS byte plus the version words and the repaired container CRCs; nothing else changes. TLS is then encrypted but not authenticated. Unverified on real hardware.",
        "model": "WBS08",
        "version": NEW_VERSION,
        "stockVersion": STOCK_VERSION,
        "bootloader": 12,
        "container": "wbs08-sectioned",
        "sourceSize": STOCK_SIZE,
        "outputSize": len(out),
        "sourceSha256": STOCK_SHA256,
        "outputSha256": sha(bytes(out)),
        "url": "https://cdnfw.withings.net/wbs08/wbs08_3201_xtPZbO.bin",
        "ownerProtocol": 1,
        "hostLimit": 48,
        "maxSize": 2097152,
        "applicationMaxSize": APP_SIZE,
        "expansionAt": APP_FILE,
        "expansionSize": 0,
        "releaseStatus": "candidate",
        "resources": resources,
        "writes": writes,
    }
    OUT.write_text(json.dumps(recipe, indent=2) + "\n")
    print(f"{OUT}: {len(out)} bytes, {recipe['outputSha256']}, {len(writes)} writes")


if __name__ == "__main__":
    main()
