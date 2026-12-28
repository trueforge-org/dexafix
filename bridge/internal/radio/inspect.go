package radio

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// GATTReport exposes only validated standard fields, never bus paths or raw values.
type GATTReport struct {
	DeviceInformation bool   `json:"deviceInformation"`
	BatteryService    bool   `json:"batteryService"`
	Model             string `json:"model,omitempty"`
	Firmware          string `json:"firmware,omitempty"`
	Hardware          string `json:"hardware,omitempty"`
	Software          string `json:"software,omitempty"`
	Battery           *uint8 `json:"batteryPercent,omitempty"`
}

var (
	ErrGATTDenied      = errors.New("Bluetooth access denied")
	ErrGATTTarget      = errors.New("selected Bluetooth candidate no longer resolves uniquely")
	ErrGATTUnsupported = errors.New("standard GATT inspection is unsupported on this platform")
)

var (
	modelNumber    = regexp.MustCompile(`^WBS[0-9]{2}$`)
	revisionNumber = regexp.MustCompile(`^[vV]?[0-9]{1,5}([._-][0-9]{1,5}){0,3}$`)
)

func safeModel(value []byte) string {
	if len(value) > 24 {
		return ""
	}
	s := strings.TrimSpace(string(value))
	switch s {
	case "Body", "Body+", "Body Cardio", "Body Comp", "Body Scan", "Body Smart", "Sleep", "Sleep Analyzer", "WSM02":
		return s
	}
	if modelNumber.MatchString(s) {
		return s
	}
	return ""
}

func safeRevision(value []byte) string {
	if len(value) > 24 {
		return ""
	}
	s := strings.TrimSpace(string(value))
	if revisionNumber.MatchString(s) {
		return s
	}
	return ""
}

func safeBattery(value []byte) *uint8 {
	if len(value) != 1 || value[0] > 100 {
		return nil
	}
	n := value[0]
	return &n
}

// GATTProgress reports fixed stage, service and field labels, outcomes, and bounded local write lengths.
// Calls are synchronous on the inspection's Go caller, never on a native callback queue.
type GATTProgress func(GATTItem, GATTOutcome)

type GATTItem uint8

const (
	GATTConnection GATTItem = iota
	GATTServiceDiscovery
	GATTDeviceInformation
	GATTBatteryService
	GATTWithingsService
	GATTModel
	GATTFirmware
	GATTHardware
	GATTSoftware
	GATTBattery
	GATTCleanup
	gattMaxWriteLength
	gattWithingsProfile   // followed by one item per known profile
	gattWPPCharacteristic = gattWithingsProfile + maxInspectionProfiles
)

func (i GATTItem) String() string {
	labels := [...]string{"native connection", "service discovery", "standard GATT Device Information", "standard GATT Battery Service", "known Withings service", "standard GATT Model", "standard GATT Firmware revision", "standard GATT Hardware revision", "standard GATT Software revision", "standard GATT Battery level", "cleanup", "CoreBluetooth maximum write length (with response)"}
	if int(i) < len(labels) {
		return labels[i]
	}
	if index := int(i) - int(gattWithingsProfile); index >= 0 && index < len(withingsInspectionProfiles) {
		return "known Withings service (" + withingsInspectionProfiles[index].Profile + " profile)"
	}
	if index := int(i) - int(gattWPPCharacteristic); index >= 0 && index < len(withingsInspectionProfiles) {
		return "WPP characteristic (" + withingsInspectionProfiles[index].Profile + " profile)"
	}
	return "unknown stage"
}

type GATTOutcome uint16

const (
	GATTStarting GATTOutcome = iota
	GATTComplete
	GATTPresent
	GATTNotExposed
	GATTCollected
	GATTInvalid
	GATTDenied
	GATTTimeout
	GATTCanceled
	GATTFailed
	GATTReused
	GATTLeftConnected
	gattUnavailable
	gattWriteLengthBase // numeric outcomes start at base + 1
)

// A GATT characteristic value cannot exceed 512 bytes. Omit an unavailable or
// out-of-range platform result rather than guessing a link size.
const maxGATTValueLength = 512

func (o GATTOutcome) String() string {
	labels := [...]string{"starting", "complete", "present", "not exposed", "collected", "invalid", "denied", "timeout", "canceled", "failed", "using existing connection", "left existing connection open", "unavailable"}
	if int(o) < len(labels) {
		return labels[o]
	}
	if n := int(o) - int(gattWriteLengthBase); n > 0 && n <= maxGATTValueLength {
		return fmt.Sprintf("%d bytes", n)
	}
	return "unknown outcome"
}

func writeLengthOutcome(n int) GATTOutcome {
	if n <= 0 || n > maxGATTValueLength {
		return gattUnavailable
	}
	return gattWriteLengthBase + GATTOutcome(n)
}

func (p GATTProgress) emit(item GATTItem, outcome GATTOutcome) {
	if p != nil {
		p(item, outcome)
	}
}

func (p GATTProgress) services(r GATTReport, withings withingsServiceMask) {
	p.emit(GATTServiceDiscovery, GATTComplete)
	for _, s := range []struct {
		item    GATTItem
		present bool
	}{
		{GATTDeviceInformation, r.DeviceInformation}, {GATTBatteryService, r.BatteryService}, {GATTWithingsService, withings != 0},
	} {
		outcome := GATTNotExposed
		if s.present {
			outcome = GATTPresent
		}
		p.emit(s.item, outcome)
	}
	for i := range withingsInspectionProfiles {
		if withings&(1<<i) != 0 {
			p.emit(gattWithingsProfile+GATTItem(i), GATTPresent)
		}
	}
}

func progressOutcome(err error) GATTOutcome {
	switch {
	case err == nil:
		return GATTComplete
	case errors.Is(err, errGATTAbsent):
		return GATTNotExposed
	case errors.Is(err, ErrGATTDenied):
		return GATTDenied
	case errors.Is(err, context.DeadlineExceeded):
		return GATTTimeout
	case errors.Is(err, context.Canceled):
		return GATTCanceled
	default:
		return GATTFailed
	}
}

func (r *GATTReport) collect(field GATTItem, value []byte) GATTOutcome {
	var collected bool
	switch field {
	case GATTModel:
		r.Model = safeModel(value)
		collected = r.Model != ""
	case GATTFirmware:
		r.Firmware = safeRevision(value)
		collected = r.Firmware != ""
	case GATTHardware:
		r.Hardware = safeRevision(value)
		collected = r.Hardware != ""
	case GATTSoftware:
		r.Software = safeRevision(value)
		collected = r.Software != ""
	case GATTBattery:
		r.Battery = safeBattery(value)
		collected = r.Battery != nil
	}
	if collected {
		return GATTCollected
	}
	return GATTInvalid
}

// The native 32-bit mask reserves its first two bits for standard services
// and leaves the sign bit unused.
const maxInspectionProfiles = 29

var withingsInspectionProfiles = func() []scale.WPPService {
	profiles := scale.WPPServices()
	return profiles[:min(len(profiles), maxInspectionProfiles)]
}()

type withingsServiceMask uint32

func knownWithingsMask(uuid string) withingsServiceMask {
	for i, profile := range withingsInspectionProfiles {
		if uuid == profile.Service {
			return 1 << i
		}
	}
	return 0
}

func knownWithingsServices() []string {
	services := make([]string, len(withingsInspectionProfiles))
	for i, profile := range withingsInspectionProfiles {
		services[i] = profile.Service
	}
	return services
}
