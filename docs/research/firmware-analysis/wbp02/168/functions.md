# Notable functions

Addresses are the decompiled-dump labels in
`elf-decompiled/<label>/functions/<name>@<addr>.c`. Where two addresses exist for a
name (PLT thunk + body) the body is listed. All are little-endian MIPS32.

## `homed` (camera/media brain)

| Function | Address | What it does |
| --- | --- | --- |
| `InitializeWebrtc` | 0x46f8e8 | sets up the Google WebRTC/libjingle stack |
| `ResetWebrtc` | 0x468c6c (also 0x471cd0) | tears down / resets a WebRTC session |
| `GetSupportedVideoCryptoSuites` | 0x721d30 | SRTP suites offered for video |
| `GetSupportedAudioCryptoSuites` | 0x721b58 | SRTP suites offered for audio |
| `GetSupportedDataCryptoSuites` | 0x721d18 | SRTP suites for the data channel |
| `GetSupportedDefaultCryptoSuites` | 0x721c74 | default crypto suite set |
| `CameraWatchdog` | 0x47cba0 | camera liveness watchdog |
| `SetCameraDelay` | 0x63b84c | camera timing/delay control |
| `AlsaSoundSystem` | 0x5ac930 | ALSA sound backend for WebRTC |
| `CreatePlatformSoundSystem` | 0x5a7118 | audio device factory |
| `PlatformSoundSystemFactory` | 0x5a6ba0 | audio device factory entry |
| `CreateSoundclip` | 0x58b4e0 | load a sound clip |
| `ClearSoundDeviceLocatorList` | 0x5a6c38 | audio device enumeration |
| `TimeToNextUpdate` | 0x673278 | schedules periodic work (e.g. timelapse/CVR) |

`homed` also references the camera-firmware entry points `mxcam_boot_firmware` and
`mxcam_upgrade_firmware` (string xrefs; see [`strings.md`](strings.md)).

## `libfpkg.so` (signed container)

| Function | Address | What it does |
| --- | --- | --- |
| `fpkg_read` | 0x11b54 | streaming header parser (magic→product→type→version→size→offset) |
| `fpkg_read_verify_f` | 0x13334 | read + verify digest/signature against a key |
| `fpkg_read_eof` | 0x12ed4 | checks trailing digest/sig; flags truncation/extra bytes |
| `fpkg_type2str` | 0x13740 | maps firmware type → name (`bootloader1`/`bootloader2`/…) |
| `fpkg_str2type` | 0x13808 | inverse mapping |
| `fpkg_create` | 0x10d14 | build+sign a package (uses `RSA_sign`, `PEM_read_RSAPrivateKey`) |
| `read_elt` | 0x1174c | read one length-typed element from the stream |

Crypto imports used by the above: `SHA1_Init/Update/Final`, `RSA_verify`, `RSA_sign`,
`PEM_read_RSA_PUBKEY`, `RSA_size`.

## `libufw.so` (firmware upgrade)

| Function | Address | What it does |
| --- | --- | --- |
| `fpkg_read_verify_f` (thunk) | 0x16710 | drives verified download |
| `curl_easy_perform` (thunk) | 0x16770 | performs the HTTP(S) download |
| `libconf_get_board_wsconf` (thunk) | 0x16780 | reads board web-service config |
| `libconf_get_int_default` (thunk) | 0x16740 | reads version/int keys |

(Bodies are the vendor upgrade routines that open the UBI volume, write, rename and
finalize — see [`06-update.md`](06-update.md).)

## `libpairing.so` (onboarding)

| Function | Address | What it does |
| --- | --- | --- |
| `FRAGFsmInit` | 0x47350 | init the fragmentation FSM |
| `FRAGFsmOpen` | 0x47524 | open a fragmented link |
| `FRAGFsmSendPacket` | 0x47b8c | send a packet (fragmented) |
| `FRAGFsmReportRxFrame` | 0x48464 | feed a received frame to the FSM |
| `FRAGFsmReportLinkDown` | 0x47c30 | handle link loss |
| `FRAGFsmClose`/`FRAGFsmDestroy` | 0x476b8 / 0x474b8 | teardown |

Helpers: `fdump_array_uint8/uint32/int32`, `fdump_string` (0x1efac–0x1f1f0) —
debug dumpers for the pairing frames.

## Count overview

Largest own code units by decompiled-function count: `homed` 8679, `nm` 1305,
`libpairing.so` 1184, `libws.so` 551, `iapd` 547, `libimg.so` 495, `libmxuvc.so` 490,
`logevent` 384, `mmid` 347, `libwithings.so` 343, `xmppd` 317, `mcud` 289,
`libamazon.so` 257, `libencode.so` 234, `statd` 216, `libufw.so` 178, `soundet` 170,
`libconf.so` 154, `updated` 153, `sessiond` 124, `libaple.so` 111.
