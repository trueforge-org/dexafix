"""Compare DexaFix's firmware patcher and checker (pkg/yow/patch, through tools/yowfirmware) with
YourOwnWeigh's (bridge/src/yow_bridge/firmware/__init__.py). It runs inside the container that
run.sh makes, because it imports YOW's code.

1. For every recipe, YOW's apply() and `yowfirmware patch` must give identical bytes.
2. For a fixed list of mutations of the stock and the patched images, YOW's inspect() and
   `yowfirmware inspect` must both refuse, or both accept with the same report. Every mutation is
   tried as it is, with the header checksums put right and with all checksums put right, so that the
   checks behind the checksums are reached too.

The port differs from YOW on purpose in three ways, none of which these cases reach: it refuses
hexadecimal with whitespace and negative offsets in a recipe (no real recipe has either), and its
report has no releaseId. releaseStatus is compared where YOW reports it (its WBS13 report has none).
"""

import argparse
import concurrent.futures
import hashlib
import json
import os
import struct
import subprocess
import sys
import tempfile
import zlib
from pathlib import Path

MODELS = ("WBS02", "WBS03", "WBS04", "WBS05", "WBS05S", "WBS06", "WBS13")
# Where the fixed header of each container ends.
HEADER = {"WBS13": 88, "WBS05S": 0x68}


def get(data, at):
    return struct.unpack_from("<I", data, at)[0]


def put(data, at, value):
    if 0 <= at <= len(data) - 4:
        struct.pack_into("<I", data, at, value & 0xFFFFFFFF)


def records(model, image):
    """The section records of a sound image, as (record, start field, size field, checksum field)."""
    if model == "WBS13":
        return [(at, at + 4, at + 8, at + 12) for at in range(4, 84, 20)]
    if model == "WBS05S":
        found, at = [], 4
        while at + 4 <= 0x64:
            if get(image, at) == 0x000C000A:  # the end marker
                at += 16
                continue
            found.append((at, at + 4, at + 8, at + 12))
            at += 20
        return found
    return [(at, at + 4, at + 8, at + 12) for at in range(0x30, 0x80, 20)]


def sections(model, image):
    """The (start, size) of each section of a sound image."""
    return [(get(image, start), get(image, size)) for _, start, size, _ in records(model, image)]


def repair(model, layout, data, full):
    """Puts the checksums right for what the fields of data say now. layout is the records of the
    image before the mutation; full includes the sections' checksums."""
    if len(data) < 0x100:
        return data
    out = bytearray(data)
    if full:
        for i, (_, start, size, check) in enumerate(layout):
            first = get(out, start)
            end = first + get(out, size)
            if model not in HEADER:  # a four-section checksum runs up to the next section
                end = get(out, layout[i + 1][1]) if i < 3 else len(out) - 4
            put(out, check, zlib.crc32(out[first:end]))
    if model == "WBS13":
        put(out, 84, zlib.crc32(out[:84]))
    elif model == "WBS05S":
        put(out, 0x64, zlib.crc32(out[:0x64]))
    else:
        if full:
            put(out, 0x14, get(out, 0x3C))
        put(out, 0x28, zlib.crc32(out[:0x28]))
        put(out, 0x80, zlib.crc32(out[0x2C:0x80]))
        put(out, len(out) - 4, zlib.crc32(out[:-4]))
    return bytes(out)


def mutations(model, recipe, image):
    """The fixed list: (name, mutated bytes), before any checksum is put right."""

    def words(*changes):
        out = bytearray(image)
        for at, value in changes:
            put(out, at, value)
        return bytes(out)

    def flip(at, mask=1):
        out = bytearray(image)
        out[at] ^= mask
        return bytes(out)

    yield "unchanged", image
    for at in range(0, HEADER.get(model, 0x84), 4):
        old = get(image, at)
        for label, value in (("bit0", old ^ 1), ("zero", 0), ("ones", 0xFFFFFFFF), ("plus4", old + 4),
                             ("minus4", old - 4), ("bit24", old ^ 1 << 24)):
            yield f"header word {at:#x} {label}", words((at, value))
    layout = records(model, image)
    for i, (start, size) in enumerate(sections(model, image)):
        for label, at in (("first", start), ("middle", start + size // 2), ("last", start + size - 1),
                          ("tail word", start + size - 4)):
            yield f"section {i + 1} {label} byte", flip(at)
    # One record copied over another: duplicates, gaps and wrong order.
    for i, (a, *_) in enumerate(layout):
        for j, (b, *_) in enumerate(layout):
            if i != j:
                out = bytearray(image)
                out[b:b + 20] = image[a:a + 20]
                yield f"record {i + 1} copied over record {j + 1}", bytes(out)

    app, size = sections(model, image)[0]
    for label, value in (("zero", 0), ("bit2", get(image, app) ^ 4)):
        yield f"stack pointer {label}", words((app, value))
    reset = get(image, app + 4)
    base = {"WBS13": 0x08008000, "WBS05S": 0}.get(model, 0x4000)
    for label, value in (("no thumb bit", reset & ~1), ("zero", 0), ("below", (base - 1) | 1),
                         ("first", base | 1), ("last", base + size - 1), ("beyond", (base + size) | 1)):
        yield f"reset vector {label}", words((app + 4, value))

    version = get(image, app + size - 4)
    runtime = recipe.get("runtimeVersionOffset") if model == "WBS13" else recipe["expansionAt"] - 4
    if model != "WBS05S":
        yield "runtime version plus 1", words((runtime, get(image, runtime) + 1))
    # The version changed everywhere it is written, and left out in one place at a time.
    places = {"WBS13": [20, app + size - 4, runtime], "WBS05S": [0x14, app + size - 4]}.get(
        model, [8, 0x40, app + size - 4, runtime])
    if model == "WBS05S":
        places[0] = layout[0][0] + 16
    for value in (0, 1, version + 1, 0xFFFFFF, 0x1000000):
        yield f"version {value} everywhere", words(*((at, value) for at in places))
    for skip in places:
        yield f"version changed except at {skip:#x}", words(*((at, version + 1) for at in places if at != skip))
    for i, (record, *_) in enumerate(layout[1:], 2):
        yield f"section {i} version plus 1", words((record + 16, get(image, record + 16) + 1))

    for label, length in (("to nothing", 0), ("to 255 bytes", 0xFF), ("to 256 bytes", 0x100),
                          ("to the header", 0x200), ("to half", len(image) // 2), ("by 64", len(image) - 64),
                          ("by 4", len(image) - 4), ("by 1", len(image) - 1)):
        yield f"truncated {label}", image[:length]
    for label, extra in (("1 byte", 1), ("4 bytes", 4), ("64 bytes", 64),
                         ("up to the limit", recipe["maxSize"] - len(image)),
                         ("past the limit", recipe["maxSize"] - len(image) + 1)):
        longer = image + bytes(extra)
        yield f"trailing {label}", longer
        if model not in HEADER:
            out = bytearray(longer)
            put(out, 0, len(out))
            yield f"trailing {label}, length updated", bytes(out)


class Comparison:
    def __init__(self, firmware, tool, work):
        self.firmware, self.tool, self.work = firmware, tool, work
        self.failures = []

    def fail(self, model, what, detail):
        self.failures.append(f"{model}: {what}: {detail}")
        print(f"DISAGREE {self.failures[-1]}", flush=True)

    def theirs(self, model, data):
        try:
            r = self.firmware.inspect(data, model)
        except (ValueError, struct.error) as error:
            return None, str(error)
        keys = ("version", "size", "sha256", "bootloader", "classification", "releaseStatus")
        return {k: r[k] for k in keys if r.get(k) is not None}, ""

    def ours(self, model, data):
        fd, path = tempfile.mkstemp(dir=self.work)
        with os.fdopen(fd, "wb") as out:
            out.write(data)
        run = subprocess.run([self.tool, "inspect", "--model", model, path], capture_output=True, timeout=60)
        os.unlink(path)
        if run.returncode == 1 and run.stderr.startswith(b"yowfirmware:"):
            return None, run.stderr.decode(errors="replace").strip()
        if run.returncode != 0:
            raise AssertionError(f"exit {run.returncode}: {run.stderr[:2000]!r}")
        return json.loads(run.stdout), ""

    def inspect(self, model, what, data):
        """Compares one image; says whether YOW accepted it."""
        theirs, their_error = self.theirs(model, data)
        try:
            ours, our_error = self.ours(model, data)
        except (AssertionError, subprocess.TimeoutExpired) as error:
            self.fail(model, what, f"yowfirmware broke: {error}")
            return False
        if theirs is not None and ours is not None:
            ours = {k: ours.get(k) for k in theirs}
        if theirs != ours:
            self.fail(model, what, f"YOW {theirs or their_error}; DexaFix {ours or our_error}")
        return theirs is not None

    def apply(self, model, stock):
        theirs = self.firmware.apply(stock, model)
        source, target = self.work / f"{model}.stock", self.work / f"{model}.patched"
        source.write_bytes(stock)
        run = subprocess.run([self.tool, "patch", "--model", model, "--stock", source, "--out", target],
                             capture_output=True, timeout=60)
        if run.returncode != 0:
            self.fail(model, "patch", run.stderr.decode(errors="replace").strip())
        elif target.read_bytes() != theirs:
            self.fail(model, "patch", "the bytes differ from YOW's apply()")
        return theirs


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--tool", required=True, help="the yowfirmware binary")
    parser.add_argument("--yow", required=True, help="the YOW checkout")
    parser.add_argument("--stock", required=True, help="the stock images, as <sha256>.bin")
    args = parser.parse_args()

    sys.path.insert(0, str(Path(args.yow) / "bridge" / "src"))
    from yow_bridge import firmware

    if sorted(firmware.RELEASES) != list(MODELS):
        raise SystemExit(f"YOW has other models: {sorted(firmware.RELEASES)}")

    with tempfile.TemporaryDirectory() as tmp, concurrent.futures.ThreadPoolExecutor(os.cpu_count()) as pool:
        compare = Comparison(firmware, args.tool, Path(tmp))
        images = {}
        for model in MODELS:
            recipe = firmware.recipe(model)
            stock = (Path(args.stock) / f"{recipe['sourceSha256']}.bin").read_bytes()
            images[model] = {"stock": stock, "patched": compare.apply(model, stock)}
            print(f"{model}: apply compared", flush=True)

        for model in MODELS:
            recipe, seen, jobs = firmware.recipe(model), set(), []

            def add(what, data):
                digest = hashlib.sha256(data).digest()
                if digest not in seen:
                    seen.add(digest)
                    jobs.append(pool.submit(compare.inspect, model, what, data))

            for kind, image in images[model].items():
                layout = records(model, image)
                for name, data in mutations(model, recipe, image):
                    add(f"{kind}, {name}", data)
                    add(f"{kind}, {name}, header checksums repaired", repair(model, layout, data, False))
                    add(f"{kind}, {name}, all checksums repaired", repair(model, layout, data, True))
            # The images of the other models, which mostly are not this model's.
            for other in MODELS:
                for kind, image in images[other].items():
                    add(f"the {kind} image of {other}", image)
            accepted = sum(job.result() for job in jobs)
            print(f"{model}: {len(jobs)} images inspected, {accepted} accepted by YOW", flush=True)

        if compare.failures:
            raise SystemExit(f"{len(compare.failures)} disagreements")


if __name__ == "__main__":
    main()
