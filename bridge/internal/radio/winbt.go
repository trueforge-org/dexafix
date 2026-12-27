package radio

// The part of Bluetooth Classic on Windows that needs no Windows, so that it is tested everywhere:
// reading the structures of bluetoothapis.h and the order of the inquiries. radio_windows_classic.go
// makes the calls.

import (
	"context"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	bridgeclassic "github.com/trueforge-org/dexafix/pkg/yow/bridge/classic"
)

// BLUETOOTH_DEVICE_INFO: dwSize, 4 bytes of padding, the address (a ULONGLONG), the class, three
// BOOLs, two SYSTEMTIMEs of 8 WORDs and BLUETOOTH_MAX_NAME_SIZE (248) UTF-16 units.
const (
	deviceInfoSize = 560
	atAddress      = 8
	atConnected    = 20
	atRemembered   = 24
	atAuthed       = 28
	atLastSeen     = 32
	atName         = 64
)

type winDevice struct {
	address                              uint64
	name                                 string
	connected, remembered, authenticated bool
	lastSeen                             time.Time // zero when Windows gave none
}

// parseDeviceInfo reads one BLUETOOTH_DEVICE_INFO.
func parseDeviceInfo(raw []byte) (winDevice, bool) {
	if len(raw) < deviceInfoSize {
		return winDevice{}, false
	}
	word := func(at int) int { return int(binary.LittleEndian.Uint16(raw[at:])) }
	flag := func(at int) bool { return binary.LittleEndian.Uint32(raw[at:]) != 0 }
	d := winDevice{
		address:   binary.LittleEndian.Uint64(raw[atAddress:]) & (1<<48 - 1),
		connected: flag(atConnected), remembered: flag(atRemembered), authenticated: flag(atAuthed),
	}
	// SYSTEMTIME: year, month, day of the week, day, hour, minute, second, milliseconds. It is read as
	// UTC.
	if year := word(atLastSeen); year != 0 {
		d.lastSeen = time.Date(year, time.Month(word(atLastSeen+2)), word(atLastSeen+6),
			word(atLastSeen+8), word(atLastSeen+10), word(atLastSeen+12), word(atLastSeen+14)*int(time.Millisecond), time.UTC)
	}
	var name []uint16
	for at := atName; at+1 < deviceInfoSize; at += 2 {
		unit := binary.LittleEndian.Uint16(raw[at:])
		if unit == 0 {
			break
		}
		name = append(name, unit)
	}
	d.name = string(utf16.Decode(name))
	return d, true
}

// formatAddress writes a Bluetooth address, its most significant byte first.
func formatAddress(a uint64) string {
	return fmt.Sprintf("%02X:%02X:%02X:%02X:%02X:%02X", byte(a>>40), byte(a>>32), byte(a>>24), byte(a>>16), byte(a>>8), byte(a))
}

func parseAddress(s string) (uint64, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 6 {
		return 0, fmt.Errorf("invalid Bluetooth address %q", s)
	}
	var a uint64
	for _, p := range parts {
		b, err := strconv.ParseUint(p, 16, 8)
		if err != nil || len(p) != 2 {
			return 0, fmt.Errorf("invalid Bluetooth address %q", s)
		}
		a = a<<8 | b
	}
	return a, nil
}

// An inquiry is a multiple of 1.28 s, of at most 48. Short ones are repeated, because Windows tells
// the devices only when an inquiry ends; inquiryMargin is left for the names it then asks for.
const (
	inquiryUnit   = 1280 * time.Millisecond
	inquiryTurn   = 4
	inquiryMargin = 2 * time.Second
	clockSlack    = 2 * time.Second
)

// deviceSearch enumerates the devices, after an inquiry of that many units when inquiry is not 0, and
// passes each BLUETOOTH_DEVICE_INFO on. It blocks and cannot be interrupted.
type deviceSearch func(inquiry byte, each func(raw []byte)) error

// scanDevices reports the remembered and connected devices, then those of one inquiry after another
// until ctx ends or there is no time left for one. A search that is still running when ctx ends is
// left behind.
func scanDevices(ctx context.Context, search deviceSearch, now func() time.Time, found func(bridgeclassic.Device)) error {
	for turn := 0; ctx.Err() == nil; turn++ {
		var inquiry byte
		if turn > 0 {
			inquiry = inquiryTurn
			if deadline, ok := ctx.Deadline(); ok {
				units := int64((deadline.Sub(now()) - inquiryMargin) / inquiryUnit)
				if units < 1 {
					// A scan too short for an inquiry and its margin still gets one.
					if turn > 1 {
						return nil
					}
					units = 1
				}
				inquiry = byte(min(units, inquiryTurn))
			}
		}
		start := now()
		devices := make(chan winDevice)
		done := make(chan error, 1)
		go func() {
			done <- search(inquiry, func(raw []byte) {
				if d, ok := parseDeviceInfo(raw); ok {
					select {
					case devices <- d:
					case <-ctx.Done():
					}
				}
			})
		}()
		for running := true; running; {
			select {
			case <-ctx.Done():
				return nil
			case d := <-devices:
				found(reported(d, inquiry != 0, start, now()))
			case err := <-done:
				if err != nil {
					return fmt.Errorf("Bluetooth scan failed: %w", err)
				}
				running = false
			}
		}
	}
	return nil
}

// reported says what a device of a search is. Windows does not say whether an inquiry heard a device
// it remembers: that is taken from the time it was last seen, and a device that is neither remembered
// nor connected can only come from an inquiry.
func reported(d winDevice, inquiry bool, start, now time.Time) bridgeclassic.Device {
	known := d.remembered || d.authenticated || d.connected
	recent := !d.lastSeen.Before(start.Add(-clockSlack)) && !d.lastSeen.After(now.Add(clockSlack))
	return bridgeclassic.Device{
		Address: formatAddress(d.address), Name: d.name,
		Seen: inquiry && (!known || recent), Paired: d.remembered || d.authenticated, Connected: d.connected,
	}
}
