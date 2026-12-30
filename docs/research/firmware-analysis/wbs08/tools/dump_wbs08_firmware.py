#!/usr/bin/env python3
"""Back up both WBS08/Body Scan external firmware images over UART.

Usage: python3 tools/dump_wbs08_firmware.py PORT local/firmware/wbs08

Uses the WBS08 shell at 1 Mbaud with paced CRLF commands. Sends only a blank
prompt request, ``probe``, ``update state``, and ``spiflash dump``. No setup,
reset, power-management, erase, or flash-program commands are sent. The probe
contains the device secret; all received bytes and the transmitted commands are
saved privately alongside the images, including on failure.

Each slot has a 0x84-byte header followed by four contiguous components:
application, bootloader, Wi-Fi and Bluetooth. Their offsets, sizes, versions and
CRCs come from the scale's own ``update state`` report, so the two slots may hold
different versions. Every component CRC is checked before a .bin is published.

The size of the header matches the older WBS06 container, which ends with a
whole-image CRC. When the header is recognised as that container, its extent and
whole-image CRC are checked too. Otherwise the four bytes after the last
component are kept, and the receipt says ``containerVerified: false``. Partial
reads resume after verifying the live header and the last saved chunk. This tool
does not produce a patched OTA image.
"""

from __future__ import annotations

import argparse
from datetime import datetime
import hashlib
import json
import os
from pathlib import Path
import re
import struct
import sys
import time
import zlib

from dump_wbs13_firmware import LoggedSerial, command, private_open, read_dump
from uart_fw_dump import DumpError, wait_for_shell


SLOTS = ((1, 0x18000), (2, 0x20C000))
SLOT_CAPACITY = SLOTS[1][1] - SLOTS[0][1]
HEADER_SIZE = 0x84
TRAILER_SIZE = 4
COMPONENTS = ("app", "bootloader", "wifi2", "bluetooth2")


def check_probe(reply):
    if not re.search(rb"(?m)^name=Body Scan\r*$", reply):
        raise DumpError("Probe is not a WBS08/Body Scan")


def parse_state(reply):
    """Return the slots of ``update state``, refusing any unfamiliar layout."""
    text = reply.decode("latin1").replace("\r", "")
    blocks = re.split(r"(?m)^Firmware (\d+) addr=0x([0-9A-Fa-f]+):$", text)
    found = [(int(blocks[i]), int(blocks[i + 1], 16)) for i in range(1, len(blocks), 3)]
    if found != list(SLOTS):
        raise DumpError("Device slot map differs from the observed WBS08 layout")
    slots = []
    for index, (number, base) in enumerate(found):
        block = blocks[3 + index * 3]

        def field(label):
            values = re.findall(rf"(?m)^{re.escape(label)}=(\S+)$", block)
            if len(values) != 1:
                raise DumpError(f"fw{number}: expected one '{label}' in update state")
            return values[0]

        names = tuple(re.findall(r"(?m)^(\w+)\.offset=", block))
        if names != COMPONENTS:
            raise DumpError(f"fw{number}: unrecognised components {names}")
        components, end = [], HEADER_SIZE
        for name in names:
            if field(f"{name} crc is valid") != "yes":
                raise DumpError(f"fw{number}: the scale reports an invalid {name} CRC")
            try:
                offset, size, version, crc = (int(field(f"{name}.{key}"), 0) for key in
                                              ("offset", "size", "version", "extracted crc"))
            except ValueError as error:
                raise DumpError(f"fw{number}: malformed {name} entry in update state") from error
            if offset != end or size <= 0 or offset + size + TRAILER_SIZE > SLOT_CAPACITY:
                raise DumpError(f"fw{number}: components overlap, have a gap, or exceed the slot")
            components.append(dict(name=name, offset=offset, size=size, crc32=crc, version=version))
            end = offset + size
        slots.append(dict(slot=number, base=base, end=end, components=components))
    return slots


def known_container(header, size):
    """Whether the header is the WBS06-style one, for an image of this size."""
    return (struct.unpack_from("<II", header) == (size, 1)
            and struct.unpack_from("<I", header, 0x28)[0] == zlib.crc32(header[:0x28]))


def verify_image(image, slot):
    """Return the SHA-256 and whether the container itself was verified too."""
    size = slot["end"] + TRAILER_SIZE
    if len(image) != size:
        raise DumpError(f"Image length {len(image)} does not match the expected {size}")
    for part in slot["components"]:
        if zlib.crc32(image[part["offset"]:part["offset"] + part["size"]]) != part["crc32"]:
            raise DumpError(f"WBS08 {part['name']} CRC mismatch; data not published")
    known = known_container(image, size)
    if known and struct.unpack_from("<I", image, size - 4)[0] != zlib.crc32(image[:-4]):
        raise DumpError("WBS08 whole-image CRC mismatch; data not published")
    return hashlib.sha256(image).hexdigest(), known


def dump_slot(port, directory, slot, args):
    gap = args.gap_ms / 1000
    number, base, size = slot["slot"], slot["base"], slot["end"] + TRAILER_SIZE
    header = read_dump(port, base, HEADER_SIZE, gap, args.timeout, args.retries)
    target = directory / f"wbs08_fw{number}_v{slot['components'][0]['version']}.bin"
    partial = target.with_suffix(".bin.part")
    metadata = target.with_suffix(".bin.part.json")
    identity = dict(model="WBS08", base=base, size=size, header=header.hex(), chunk=args.chunk,
                    components=slot["components"])

    def result(digest, known):
        if not known:
            print(f"fw{number}: header is not the known WBS06-style container; only the component "
                  "CRCs were verified", flush=True)
        return dict(slot=number, base=base, size=size, sha256=digest, file=str(target),
                    containerVerified=known, components=slot["components"])

    if target.exists():
        image = target.read_bytes()
        if image[:HEADER_SIZE] != header:
            raise DumpError("Existing backup does not match the current slot header")
        digest, known = verify_image(image, slot)
        print(f"fw{number}: existing verified backup; SHA-256 {digest}", flush=True)
        return result(digest, known)
    # An interrupted initialisation can leave metadata without a .part file.
    # Reuse it only when it describes exactly this read.
    if metadata.exists():
        if json.loads(metadata.read_text()) != identity:
            raise DumpError("Partial backup parameters/header differ; refusing to mix reads")
    elif partial.exists():
        raise DumpError("Partial backup has no metadata; refusing to mix reads")
    else:
        with private_open(metadata, "wb") as output:
            output.write((json.dumps(identity, indent=2) + "\n").encode())
    completed = 0
    if partial.exists():
        saved = partial.read_bytes()
        completed = len(saved)
        if completed > size or (completed != size and completed % args.chunk):
            raise DumpError("Partial backup has an invalid length")
        if completed:
            if saved[:HEADER_SIZE] != header:
                raise DumpError("Partial backup header differs from the scale")
            start = (completed - 1) // args.chunk * args.chunk
            if saved[start:] != read_dump(port, base + start, completed - start, gap, args.timeout, args.retries):
                raise DumpError("Last saved chunk differs from the scale; refusing to resume")
    else:
        with private_open(partial, "wb"):
            pass
    started = report_at = time.monotonic()
    initial = completed
    print(f"fw{number}: {size:,} bytes at 0x{base:x}; resuming at {completed:,}", flush=True)
    with private_open(partial, "ab") as output:
        while completed < size:
            block = read_dump(port, base + completed, min(args.chunk, size - completed), gap, args.timeout, args.retries)
            if completed == 0 and block[:HEADER_SIZE] != header:
                raise DumpError("Slot header changed during the backup")
            output.write(block)
            os.fsync(output.fileno())
            completed += len(block)
            now = time.monotonic()
            if now - report_at >= 10 or completed == size:
                speed = (completed - initial) / max(now - started, 0.001)
                print(f"fw{number}: {completed:,}/{size:,} ({completed / size:.1%}), "
                      f"{speed:.0f} bytes/s, estimated {(size - completed) / max(speed, 1):.0f}s left", flush=True)
                report_at = now
    digest, known = verify_image(partial.read_bytes(), slot)
    partial.replace(target)
    metadata.unlink()
    print(f"fw{number}: all four component CRCs verified; SHA-256 {digest}", flush=True)
    return result(digest, known)


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("port")
    parser.add_argument("directory", type=Path)
    parser.add_argument("--baud", type=int, default=1_000_000)
    parser.add_argument("--gap-ms", type=float, default=15)
    parser.add_argument("--chunk", type=lambda value: int(value, 0), default=0x2000)
    parser.add_argument("--timeout", type=float, default=30)
    parser.add_argument("--wait-boot", type=float, default=300)
    parser.add_argument("--retries", type=int, default=20, help="attempts per chunk when the UART drops characters")
    args = parser.parse_args()
    if not HEADER_SIZE <= args.chunk <= 0x8000 or args.timeout <= 0 or args.wait_boot <= 0 or args.gap_ms < 0 or args.baud <= 0 or args.retries < 1:
        parser.error("Invalid chunk, baud, pacing, timeout or retries")
    try:
        import serial
    except ImportError:
        parser.error("Install pyserial (see tools/requirements.txt)")
    args.directory.mkdir(parents=True, exist_ok=True, mode=0o700)
    stamp = datetime.now().strftime("%Y%m%d-%H%M%S") + f"-{os.getpid()}"
    raw_path = args.directory / f"uart-{stamp}.raw.log"
    tx_path = args.directory / f"uart-{stamp}.commands.jsonl"
    print(f"Complete received UART log: {raw_path}\nCommand log: {tx_path}", flush=True)
    try:
        with private_open(raw_path, "wb") as raw, private_open(tx_path, "wb") as tx:
            with serial.Serial(args.port, args.baud, timeout=0.05, write_timeout=5) as serial_port:
                port = LoggedSerial(serial_port, raw, tx)
                port.sent("")
                wait_for_shell(port, args.wait_boot)
                check_probe(command(port, "probe", args.gap_ms / 1000, args.timeout))
                slots = parse_state(command(port, "update state", args.gap_ms / 1000, args.timeout))
                results = [dump_slot(port, args.directory, slot, args) for slot in slots]
                port.reset_input_buffer()
        receipt = args.directory / f"backup-{stamp}.json"
        with private_open(receipt, "wb") as file:
            file.write((json.dumps(dict(model="WBS08", slots=results, rawLog=str(raw_path), commandLog=str(tx_path)), indent=2) + "\n").encode())
        print(f"Both slots verified. Backup receipt: {receipt}", flush=True)
        print("No reset or setup command was sent.", flush=True)
        return 0
    except (DumpError, OSError, serial.SerialException, ValueError) as error:
        print(f"Backup stopped: {error}. Raw logs and partial files retained.", file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        print("Interrupted. Rerun the same command to resume; logs and partial files retained.", file=sys.stderr)
        return 130


if __name__ == "__main__":
    raise SystemExit(main())
