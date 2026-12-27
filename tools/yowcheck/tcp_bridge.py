"""Run YourOwnWeigh's bridge with a TCP link instead of Bluetooth, against the simulated scale of
`yowsim wpp` (pkg/yow/yowtest/wppsim, which documents the messages). It stands for both of YOW's
backends: for a Classic scale the writes and notifications are pieces of the serial stream.

It replaces the function that picks YOW's Bluetooth backend and then starts `yow_bridge` as
`python -m yow_bridge` would, with the same arguments. YOW's files stay as they are. The address of
the simulator is in the environment variable DEXAFIX_WPPSIM, as host:port. It runs inside the
container that run.sh makes, with YOW's sources on PYTHONPATH.
"""

import asyncio
import json
import os
import runpy
import struct

import yow_bridge.transports


async def read_message(reader):
    kind, length = struct.unpack(">cI", await reader.readexactly(5))
    return kind, await reader.readexactly(length)


def message(kind, data=b""):
    return struct.pack(">cI", kind, len(data)) + data


async def open_scale(kind):
    """Send a scan or a connect and return the streams with the scale's hello."""
    host, port = os.environ["DEXAFIX_WPPSIM"].rsplit(":", 1)
    reader, writer = await asyncio.open_connection(host, int(port))
    writer.write(message(kind))
    answer, data = await read_message(reader)
    if answer != b"H":
        raise ConnectionError("the simulated scale did not say hello")
    return reader, writer, json.loads(data)


class Backend:
    """What transports/ble.py, or classic_linux.py, gives the application, over TCP."""

    def __init__(self):
        self.devices = set()
        self.stop = asyncio.Event()

    async def scan(self, seconds, found):
        self.stop.clear()
        self.devices.clear()
        _, writer, hello = await open_scale(b"S")
        writer.close()
        self.devices.add(hello["deviceId"])
        found(dict({key: hello[key] for key in ("deviceId", "name", "rssi", "modelCandidate")}, presence="seen"))
        try:
            await asyncio.wait_for(self.stop.wait(), seconds)
        except TimeoutError:
            pass

    async def connect(self, device_id, receive, disconnected):
        if device_id not in self.devices:
            raise ValueError("Scan again before connecting to this scale")
        reader, writer, hello = await open_scale(b"C")
        return Transport(reader, writer, hello, receive, disconnected)


class Transport:
    def __init__(self, reader, writer, hello, receive, disconnected):
        self.writer = writer
        self.max_write = hello["maxWrite"]
        self.wpp_profile = hello["wppProfile"]
        self.identity_only = hello["identityOnly"]
        self.task = asyncio.create_task(self.listen(reader, receive, disconnected))

    async def listen(self, reader, receive, disconnected):
        try:
            while True:
                kind, data = await read_message(reader)
                if kind == b"N":
                    receive(data)
        except (asyncio.IncompleteReadError, OSError):
            pass
        finally:
            # As Bleak does, also after a disconnect that the bridge asked for.
            disconnected()

    async def write(self, data):
        if self.writer.is_closing():
            raise ConnectionError("Scale disconnected")
        self.writer.write(message(b"W", bytes(data)))
        await self.writer.drain()

    async def disconnect(self):
        self.writer.close()
        await self.task


if __name__ == "__main__":
    # Before the application is imported: it takes the function by name.
    yow_bridge.transports.backend = lambda model: Backend()
    runpy.run_module("yow_bridge", run_name="__main__", alter_sys=True)
