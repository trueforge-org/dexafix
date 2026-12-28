# Wi-Fi and Bluetooth controllers

The two radio sections have different formats. Neither is part of the
main application's address space. The following comparisons use complete
unpadded sections, not version labels or just the first few bytes.

## Wi-Fi

The 363,805-byte WLAN image matches WSM02 1531, WBS04 1751 and 2231,
WBS05 1651, WBS06 551 and 1181, and SCT01 1401 byte for byte. The
thermometer is another non-scale product with this image. This comparison
does not extend to the host-side Wi-Fi drivers or to the whole module.

REA's Ghidra export uses entry `0x2084` at base zero. Of 1,412 discovered
functions, 1,411 have pseudocode. For `0x19a98` the journal reports bad
instructions at `0x8477f0`, **not** payload exhaustion. The mention of
50 MiB is generic troubleshooting text.

As a separate check, LLVM 22's little-endian Thumb decoder consumed both
Ghidra body ranges exactly: 221 instructions in `[0x19a98, 0x19cfa)` and
32 in `[0x19d00, 0x19d58)`. The six intervening bytes are outside those
ranges. At `0x19d40` the branch destination is `0x19d44 + 8575660 =
0x8477f0`, outside this image. That explains why decoding the local bytes
can succeed while the decompiler cannot follow that destination. It does
not recover the external code or establish its role.

## Bluetooth

The 35,769-byte section is a Broadcom-style HCD controller download stream.
Starting at zero, read a little-endian 16-bit opcode and an unsigned byte
count, then advance by that count after the three-byte header. All records
fit, and the final record ends at the exact section length.

| Record kind | Count | Bytes including headers |
| --- | ---: | ---: |
| Write RAM (`0xfc4c`) | 140 | 35,762 |
| Launch RAM (`0xfc4e`) | 1 | 7 |

The complete stream matches WBS04 2231, WBS05 1651 and WBS06 1181,
**not** WSM02 1531. A shared WLAN image therefore does not imply a shared
Bluetooth revision. The record framing is accounted for; the embedded
controller fragments were not treated as a flat application. For GATT,
see [the host application](07-ble-setup.md).
