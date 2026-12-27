# 05 — Boot chain and networking

## Boot chain (observed)

1. U-Boot (not in this image) loads `uImage` (Linux 3.14.0) + the matching
   device tree at load address `0x40008000` (`03-kernel.md`).
2. The kernel runs `/etc/init.d/rcS` (`etc/inittab`:
   `::sysinit:/etc/init.d/rcS`), which mounts `/proc`, `/sys`, tmpfs over
   `/var` (768 KiB), `/tmp`, `/dev` (+ `/dev/pts`, `/dev/mqueue`, `/dev/gadget`),
   runs `mdev -s`, sets `/sbin/mdev` as the hotplug helper, and creates `/var`
   subdirectories.
3. `rcS` hands off to the runlevel machinery: `etc/inittab` also offers a
   console login (`::askfirst:-/usr/bin/wlogin`) and a clean shutdown
   (`::shutdown:/etc/init.d/rc 7`).
4. `/etc/init.d/rc <N>` reads `etc/runlevels.conf` (one line per service: name,
   priority, and a y/n flag per runlevel 1–7) and starts each enabled service
   in priority order.

### Two cooperating layers: runlevels.conf ordering + runit supervision

`runlevels.conf` is the **boot-ordering** layer; the long-running daemons are
actually **supervised by runit**. At priority 04, `prepare_services`
(`etc/init.d/prepare_services`, observed) does:

```sh
mkdir -p /var/service
cp -r /etc/init.d/services/* /var/service   # copy so dirs are writable
runsvdir /var/service &                     # runit supervises them
```

So each service under `etc/init.d/services/*/run` (observed dirs:
`avahi-daemon`, `bluezd`, `iapd`, `logevent`, `mmid`, `msensor`, `nm`,
`rfcommd`, `screend`, `seqmand`, `sessiond`, `sonometer`, `spotify`, `sshd`,
`telnetd`, `timed`, `updated`, `wppBridged`, `wsmd`, `xmppd`) is run under a
`runsv` supervisor in the writable `/var/service` tree. This matches courk.cc's
description exactly (runit, `/var/service`, control via
`/var/service/<svc>/supervise/control`). The earlier draft noted
`runlevels.conf` but missed that the daemons run under runit — both layers are
real.

### Runlevel order (observed, `etc/runlevels.conf`, ascending priority)

```text
01 userfs, ubootenv, mediafs    02 watchdog, dbus       03 mkconf
04 hostname, prepare_services   05 syslogd              06 modules
08 wifi   09 avahi-wbp   10 avahi-daemon   11 sshd, timed   ...
```

## D-Bus — internal IPC

The **system** bus (`etc/dbus.conf`, run as root) is the primary cross-daemon
transport; it comes up at priority 02 before the daemons. Every Withings
daemon analysed in `04-userspace.md` is a D-Bus client; service names observed
include `com.withings.iapd` (`/com/withings/iapd`) and `/com/withings/seqmand`.

## Wi-Fi (Broadcom, `etc/init.d/wifi`, observed)

GPIO-sequenced power-up, then `modprobe dhd ... firmware_path=/lib/brcm/firmware.bin
nvram_path=/lib/brcm/nvram.txt mac_addr=<confutil board/mac_addr_wifi>
iface_name=eth1`. The station MAC comes from the `libconf` board config, not
chip OTP, and the interface is `eth1`. BusyBox `udhcpc`/`udhcpd` provide IPv4.
WPA/WPA2 PSK derivation is done inside `nm` (`wpa_pass2key` import) — there is
no `wpa_supplicant` binary. (An iPhone can also push Wi-Fi credentials to the
dock over iAP; see `iapd` in `04-userspace.md`.)

## Bluetooth (Broadcom, BlueZ 5.27, `etc/init.d/bluetooth` + `bluezd`, observed)

GPIO-sequenced chip power/reset, then
`brcm_patchram_plus --patchram /lib/brcm/firmware.hcd ...` to load the
controller firmware over UART and `hciattach` to bind the HCI transport, then
BlueZ. The adapter **Alias** is set to `"Withings Aura <SUFFIX>"` via a D-Bus
`org.bluez.Adapter1` property set (observed: `BTNAME="Withings Aura"" ""$SUFFIX"`,
plus `hciconfig sspmode 1`) — direct confirmation of the retail product name.
`rfcommd` + `libpairing.so` provide the "Wireless iAP" RFCOMM service
(`04-userspace.md`).

## mDNS / Avahi

`etc/init.d/avahi-wbp` (priority 09) generates an Avahi service file
advertising service type **`_withings-aura._tcp`** with a TXT record
`mac=<board MAC> version=<firmware_version>` (observed). This is how the
Withings app discovers the dock on the LAN. `wppBridged` additionally
registers via `wavahi_*` at a later stage (`04-userspace.md`).

## SSH (Dropbear)

The `sshd` runit service (`etc/init.d/services/sshd/run`, observed) runs
`exec dropbear -F`. On start it also installs a root `authorized_keys` from the
board config key `board/test_key` (`printf "ssh-rsa %s root"
$(confutil -g board/test_key)`) if present, logging
`/!\ SSH KEYS ARE AUTHORIZED /!\`. The legacy `etc/init.d/sshd` generates
`/etc/dropbear/dropbear_rsa_host_key` at first start and, on failure, falls
back to a **768-bit** RSA host key (`dropbearkey -t rsa -s 768`) — weak by
current standards (observed string, not exploited here). SSH is gated: it is
started only when `static/settings/ssh` is enabled, which a USB options file
can flip (`usb_hd_hotplug` `set_ssh_enable`, `06-update.md`).

## Firmware download transport (see 06-update.md)

The cloud-session HTTPS layer `libws.so` builds request URLs as `http%s://%s/%s`
and has a `[DBG][WS]forcing http` path and `ws_https_ca_error`/
`failure because of CA certs` handling (observed strings) — i.e. the device can
and does fall back to plaintext HTTP for some calls. courk.cc observed the
firmware itself fetched over cleartext HTTP at `/wsd01/wsd01_<ver>.bin`; the
URL is cloud-provided (`runtime/presence/fwremoteurl`) so the literal path is
not in the binary.

## Non-boot network services present

`telnetd` (a runit service dir exists but it is not enabled in `runlevels.conf`
by default), `tftpd`, `ftpd`/`ftpget`/`ftpput`, `dnsd`, `inetd`,
`fakeidentd`, `arping`, `nbd-client` — present (mostly BusyBox) for
factory/service use, not started in normal operation.

## Published analysis (courk.cc) — networking

courk.cc, *"Reverse Engineering and Exploitation of a Connected Clock"*
(independent teardown of the Aura). Confirmed against this image: runit under
`/var/service`, `dropbear`, the "Wireless iAP" RFCOMM service (courk: channels
3 and 9; here the channel is a runtime `0x%02x` SDP field), the i.MX28 /
Freescale SoC, and cleartext-HTTP-capable firmware delivery. Treat courk's
claims as third-party; the agreeing bytes/scripts are cited above. courk's two
exploits were fixed by Withings ~March 2017; this 1008 image is a 2017-03-14
build and shows the fixes (`04-userspace.md`, `06-update.md`).
