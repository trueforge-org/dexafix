from pathlib import Path
import re

log = Path("dblib.txt").read_text()

match = re.search(
    r"^299\.514\.([0-9a-fA-F]+)",
    log,
    re.MULTILINE
)

if not match:
    raise ValueError("Certificate record not found")

raw = bytes.fromhex(match.group(1))
length = int.from_bytes(raw[:2], "little")
cert = raw[2:2 + length]

assert len(cert) == length
assert cert.startswith(b"\x30\x82")

Path("certificate.der").write_bytes(cert)

print(f"Extracted {length} bytes")