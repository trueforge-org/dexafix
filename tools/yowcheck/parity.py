"""What tools/yowcheck compares between YOW's bridge and DexaFix's own, and what it allows to differ.

A walk is observed three times over: what the simulated scale received (its record), what the panel
got for each command, and what the server holds afterwards. Ids, times and the addresses that are a
scale's own are replaced first. Every difference that is left fails the check, unless INTENDED names
it with a reason.
"""

import difflib
import hashlib
import json
import re

# The differences that are meant to be there. Each rule takes (step, events) of one command and
# returns the events with the difference taken out; the reason says why it is there.
INTENDED = []


def intended(reason):
    def add(rule):
        INTENDED.append((reason, rule))
        return rule
    return add


@intended("DexaFix's bridge patches no firmware: the server sends the image it holds (design 24.7), "
          "so the panel is told of the server's work instead of the bridge's own stages, and the "
          "image has the server's file name")
def firmware_from_the_server(step, events):
    if step != "firmware.generate":
        return events
    out = []
    for event in events:
        if event["kind"] in ("accepted", "progress"):
            continue
        if event["kind"] == "result":
            event = {**event, "result": {k: v for k, v in event["result"].items() if k != "filename"}}
        out.append(event)
    return out


def scrub(value, names):
    """Replace ids, times and the case's own MAC and secret. names maps a text to what stands for it."""
    if isinstance(value, dict):
        out = {}
        for key, item in value.items():
            if key in ("observedAt", "observed", "at", "captured_at") and item is not None:
                out[key] = "<time>"
            elif key in ("artifactId", "transferId", "operationId") and item is not None:
                out[key] = "<id>"
            else:
                out[key] = scrub(item, names)
        return out
    if isinstance(value, (list, tuple)):
        return [scrub(item, names) for item in value]
    if isinstance(value, str):
        for text, stands_for in names.items():
            value = re.sub(re.escape(text), stands_for, value, flags=re.IGNORECASE)
    return value


def panel_events(messages, ok):
    """The messages of one command: kind, result or error, and the stages. How many progress messages
    a stage has depends on the clock (at most four a second), so a stage is named once. When a
    transfer fails, whether one was sent for the bytes before the failure is chance."""
    out = []
    for message in messages:
        event = {key: message[key] for key in ("kind", "name", "result", "error") if key in message}
        progress = message.get("progress")
        if progress:
            if not ok and progress.get("stage") == "transferring":
                continue
            event["progress"] = {key: progress[key] for key in ("name", "state", "stage", "bytesTotal") if key in progress}
            if message["kind"] == "progress" and out and out[-1].get("progress") == event["progress"]:
                continue
        out.append(event)
    return out


def received(entries, names):
    """What the simulated scale received, in order. The pieces of an image become their count and
    hash; the time it was sent and the id of a server write are replaced."""
    out, image = [], []

    def flush():
        if image:
            data = b"".join(image)
            out.append(f"image: {len(image)} writes, largest {max(map(len, image))}, {len(data)} bytes, "
                       f"sha256 {hashlib.sha256(data).hexdigest()}")
            image.clear()

    for entry in entries:
        event = entry["event"]
        if event == "write" and entry["ota"]:
            image.append(bytes.fromhex(entry["hex"]))
            continue
        flush()
        if event == "disconnect":  # recorded when the link's thread ends, at no fixed place
            continue
        if event == "write":
            data = bytearray.fromhex(entry["hex"])
            # A frame is 01, command, length, then type, length and value. Over Classic it is in a
            # data packet of the serial stream: 01 01 and a length of two bytes.
            at = 4 if entry.get("serial") and data[:2] == b"\x01\x01" else 0
            command = int.from_bytes(data[at + 1:at + 3], "big")
            if command == 0x170 and len(data) > at + 11 and data[at + 10] in (2, 3, 4):
                data[at + 11] = 0  # the id of a server write is random (LE only: Classic has 0 and 1)
            if command == 0x501 and len(data) >= at + 13:
                data[at + 9:at + 13] = bytes(4)  # the time now
            out.append("write " + scrub(data.hex(), {k.encode().hex(): v.encode().hex() for k, v in names.items()}))
            continue
        fields = dict(entry)
        if event == "time":
            fields["utc"] = "<time>"
        out.append(json.dumps(scrub(fields, names), sort_keys=True))
    flush()
    return out


def lines(observed, side):
    """A walk as lines of text, with the intended differences taken out."""
    out = []
    for step, events in observed["panel"]:
        for _, rule in INTENDED:
            events = rule(step, events)
        out += [f"panel {step}: {json.dumps(event, sort_keys=True)}" for event in events]
    out += [f"scale: {line}" for line in observed["scale"]]
    out += [f"server: {line}" for line in observed["server"]]
    return out


def differences(case, yow, own):
    """The differences left between the two bridges' walks of a case, as a diff."""
    a, b = lines(yow, "yow"), lines(own, "dexafix")
    return list(difflib.unified_diff(a, b, f"{case} with YOW's bridge", f"{case} with DexaFix's bridge", lineterm="", n=2))
