#!/usr/bin/env python3
"""Build pkg/recipes/WBS08/3201/df2.json from the stock image and the compiled module.

Run build.sh first to produce owner_host.bin and owner_host.elf, then:

    python3 tools/yowfirmware/wbs08/make_recipe.py [STOCK_IMAGE]

The script writes the recipe file only. It reads the hook symbol addresses from the linked
ELF through arm-none-eabi-nm, builds the expanded image in memory, checks every CRC, and
records the writes in the format patch.Apply expects.
"""
from __future__ import annotations

import hashlib
import json
import struct
import subprocess
import sys
import zlib
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
HERE = Path(__file__).resolve().parent
DEFAULT_STOCK = ROOT / "docs/research/firmware-analysis/wbs08/3201/wbs08_3201_stock.bin"
STOCK = Path(sys.argv[1]) if len(sys.argv) > 1 else DEFAULT_STOCK
MODULE_BIN = HERE / "owner_host.bin"
MODULE_ELF = HERE / "owner_host.elf"
OUT = ROOT / "pkg/recipes/WBS08/3201/df2.json"

STOCK_SHA256 = "35eb494c028cb98df81d72a12e0df1f00890d1807287b41e36993829e4e1b784"
STOCK_SIZE = 1325892
STOCK_VERSION = 3201
NEW_VERSION = 3202
APP_BASE = 0x4000
APP_FILE = 0x84
APP_SIZE = 0xC92F4
EXPANSION_AT = APP_FILE + APP_SIZE  # 0xc9378, end of the stock application
EXPANSION_SIZE = 4096
NEW_APP_SIZE = APP_SIZE + EXPANSION_SIZE
NEW_OUTPUT_SIZE = STOCK_SIZE + EXPANSION_SIZE
TLS_BYTE_AT = 0x25E3C  # VA 0x29db8: str r3 -> str r1 (clears certificate verification)
WPP_HOOK_AT = 0x458E4  # VA 0x49860: bl 0x4a948
GATE_AT = 0x45918  # VA 0x49894: restricted WPP command gate
HOST_HOOK_AT = 0x49320  # VA 0x4d29c: bl 0x3596c (host builder)
SCHEME_HOOK_AT = 0x49324  # VA 0x4d2a0: scheme choice and snprintf setup
OLD_RUNTIME_VERSION_AT = 0xC9374  # VA 0xcd2f0, last word of the stock application
NEW_RUNTIME_VERSION_AT = APP_FILE + NEW_APP_SIZE - 4  # 0xca374, VA 0xce2f0


def va(file_offset: int) -> int:
    return APP_BASE + file_offset - APP_FILE


def file(addr: int) -> int:
    return APP_FILE + addr - APP_BASE


def encode_branch(src: int, dst: int, kind: str) -> bytes:
    diff = dst - (src + 4)
    if diff & 1:
        raise ValueError(f"unaligned {kind} target")
    off = diff & 0x1FFFFFF
    s = (off >> 24) & 1
    i1 = (off >> 23) & 1
    i2 = (off >> 22) & 1
    # T4 stores J1 = NOT(I1 XOR S), J2 = NOT(I2 XOR S).
    j1 = i1 ^ s ^ 1
    j2 = i2 ^ s ^ 1
    imm10 = (off >> 12) & 0x3FF
    imm11 = (off >> 1) & 0x7FF
    first = 0xF000 | (s << 10) | imm10
    second = (0xD000 if kind == "BL" else 0x9000) | (j1 << 13) | (j2 << 11) | imm11
    return struct.pack("<HH", first, second)


def encode_bl(src: int, dst: int) -> bytes:
    return encode_branch(src, dst, "BL")


def encode_bw(src: int, dst: int) -> bytes:
    return encode_branch(src, dst, "B.W")


def symbols() -> dict[str, int]:
    out = subprocess.check_output(
        ["arm-none-eabi-nm", "-n", str(MODULE_ELF)], text=True
    )
    wanted = {
        "wbs08_wpp_hook",
        "wbs08_restricted_gate",
        "wbs08_restricted_continue",
        "wbs08_host_build",
        "wbs08_scheme_entry",
    }
    found = {}
    for line in out.splitlines():
        parts = line.split()
        if len(parts) == 3 and parts[2] in wanted:
            found[parts[2]] = int(parts[0], 16)
    missing = wanted - found.keys()
    if missing:
        raise SystemExit(f"missing symbols: {sorted(missing)}")
    return found


def u32(data: bytes, at: int) -> int:
    return struct.unpack_from("<I", data, at)[0]


def put32(data: bytearray, at: int, value: int) -> None:
    struct.pack_into("<I", data, at, value & 0xFFFFFFFF)


def crc(data: bytes) -> int:
    return zlib.crc32(data) & 0xFFFFFFFF


def sha(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def main() -> None:
    stock = STOCK.read_bytes()
    if len(stock) != STOCK_SIZE or sha(stock) != STOCK_SHA256:
        raise SystemExit("stock image is not the expected WBS08 3201 image")
    module = MODULE_BIN.read_bytes()
    if len(module) > EXPANSION_SIZE - 4:
        raise SystemExit("module is larger than the expansion minus its version word")
    sym = symbols()

    # The known-correct encoding of the stock BL at 0xcd8e4 to 0xcd524.
    if encode_bl(0xCD8E4, 0xCD524) != bytes.fromhex("fff71efe"):
        raise SystemExit("Thumb BL encoder self-check failed")

    # VA of the stock patch sites.
    wpp_va = va(WPP_HOOK_AT)
    gate_va = va(GATE_AT)
    host_va = va(HOST_HOOK_AT)
    scheme_va = va(SCHEME_HOOK_AT)

    # Hook bytes.
    wpp_hook = encode_bl(wpp_va, sym["wbs08_wpp_hook"])
    gate = (
        encode_bl(gate_va, sym["wbs08_restricted_gate"])
        + struct.pack("<H", 0x2800)  # cmp r0, #0
        + struct.pack("<H", 0xD0DD)  # beq.n 0x49858
    )
    host_hook = encode_bl(host_va, sym["wbs08_host_build"])
    scheme = encode_bw(scheme_va, sym["wbs08_scheme_entry"]) + struct.pack(
        "<H", 0xBF00
    ) * 9
    if len(gate) != 8 or len(scheme) != 22:
        raise SystemExit("hook patch length mismatch")

    # Build the expanded image and fill in the application changes.
    out = bytearray(stock[:EXPANSION_AT] + b"\0" * EXPANSION_SIZE + stock[EXPANSION_AT:])
    out[TLS_BYTE_AT] = 0x41
    out[WPP_HOOK_AT : WPP_HOOK_AT + 4] = wpp_hook
    out[GATE_AT : GATE_AT + 8] = gate
    out[HOST_HOOK_AT : HOST_HOOK_AT + 4] = host_hook
    out[SCHEME_HOOK_AT : SCHEME_HOOK_AT + 22] = scheme
    put32(out, OLD_RUNTIME_VERSION_AT, NEW_VERSION)
    out[EXPANSION_AT : EXPANSION_AT + len(module)] = module
    put32(out, NEW_RUNTIME_VERSION_AT, NEW_VERSION)

    new_app_crc = crc(out[APP_FILE : APP_FILE + NEW_APP_SIZE])
    put32(out, 0x00, NEW_OUTPUT_SIZE)
    put32(out, 0x08, NEW_VERSION)
    put32(out, 0x10, NEW_APP_SIZE)
    put32(out, 0x14, new_app_crc)
    put32(out, 0x38, NEW_APP_SIZE)
    put32(out, 0x3C, new_app_crc)
    put32(out, 0x40, NEW_VERSION)
    put32(out, 0x48, u32(out, 0x48) + EXPANSION_SIZE)
    put32(out, 0x5C, u32(out, 0x5C) + EXPANSION_SIZE)
    put32(out, 0x70, u32(out, 0x70) + EXPANSION_SIZE)
    put32(out, 0x28, crc(out[:0x28]))
    put32(out, 0x80, crc(out[0x2C:0x80]))
    put32(out, len(out) - 4, crc(out[:-4]))

    # Writes in ascending order, with each preimage hashed from the expanded image as
    # patch.Apply will see it.
    changes = [
        (0x00, out[0x00:0x04]),
        (0x08, out[0x08:0x0C]),
        (0x10, out[0x10:0x14]),
        (0x14, out[0x14:0x18]),
        (0x28, out[0x28:0x2C]),
        (0x38, out[0x38:0x3C]),
        (0x3C, out[0x3C:0x40]),
        (0x40, out[0x40:0x44]),
        (0x48, out[0x48:0x4C]),
        (0x5C, out[0x5C:0x60]),
        (0x70, out[0x70:0x74]),
        (0x80, out[0x80:0x84]),
        (TLS_BYTE_AT, out[TLS_BYTE_AT : TLS_BYTE_AT + 1]),
        (WPP_HOOK_AT, out[WPP_HOOK_AT : WPP_HOOK_AT + 4]),
        (GATE_AT, out[GATE_AT : GATE_AT + 8]),
        (HOST_HOOK_AT, out[HOST_HOOK_AT : HOST_HOOK_AT + 4]),
        (SCHEME_HOOK_AT, out[SCHEME_HOOK_AT : SCHEME_HOOK_AT + 22]),
        (OLD_RUNTIME_VERSION_AT, out[OLD_RUNTIME_VERSION_AT : OLD_RUNTIME_VERSION_AT + 4]),
        (EXPANSION_AT, bytes(out[EXPANSION_AT : EXPANSION_AT + len(module)])),
        (NEW_RUNTIME_VERSION_AT, out[NEW_RUNTIME_VERSION_AT : NEW_RUNTIME_VERSION_AT + 4]),
        (len(out) - 4, out[len(out) - 4 :]),
    ]
    expanded = bytearray(stock[:EXPANSION_AT] + b"\0" * EXPANSION_SIZE + stock[EXPANSION_AT:])
    writes = []
    end = 0
    for offset, value in changes:
        length = len(value)
        if offset < end:
            raise SystemExit("overlapping writes")
        preimage = bytes(expanded[offset : offset + length])
        expanded[offset : offset + length] = value
        writes.append(
            {
                "offset": offset,
                "length": length,
                "beforeSha256": sha(preimage),
                "hex": value.hex(),
            }
        )
        end = offset + length
    if bytes(expanded) != bytes(out):
        raise SystemExit("output bytes differ from the declared writes")

    resources = []
    for index in (1, 2, 3):
        at = 0x30 + 20 * index
        start, size, version = u32(stock, at + 4), u32(stock, at + 8), u32(stock, at + 16)
        resources.append(
            {
                "index": index,
                "type": u32(stock, at) & 0xFFFF,
                "size": size,
                "version": version,
                "sha256": sha(stock[start : start + size]),
            }
        )

    recipe = {
        "format": "DexaFix-recipe-v2",
        "id": "df2",
        "label": "DexaFix TLS bypass and BLE owner host (df2)",
        "description": "Points a Body Scan (WBS08) at a DexaFix server and gives it the owner-host protocol over Bluetooth. It clears the stock server-certificate verifier, adds WPP command 0x170 to the restricted dispatch and the stock WPP helper chain, and makes the in-code host builder and URL scheme use the stored owner host. The application is expanded by 4096 bytes and reports version 3202. Unverified on real hardware.",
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
        "applicationMaxSize": NEW_APP_SIZE,
        "expansionAt": EXPANSION_AT,
        "expansionSize": EXPANSION_SIZE,
        "releaseStatus": "candidate",
        "resources": resources,
        "writes": writes,
    }
    OUT.write_text(json.dumps(recipe, indent=2) + "\n")
    print(
        f"{OUT}: {len(out)} bytes, {recipe['outputSha256']}, {len(writes)} writes, "
        f"{len(module)} module bytes"
    )


if __name__ == "__main__":
    main()
