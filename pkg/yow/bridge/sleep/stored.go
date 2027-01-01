package sleep

import (
	"context"
	"errors"
	"fmt"
)

// Stored is what the mat's settings can be read back as. The account key and user number cannot be
// read back.
type Stored struct {
	Firmware     uint32
	Bootloader   uint32
	FactoryState *uint32 // nil: not reported
	Server       Server
	ServerErr    error // ErrServerUnsupported for stock firmware
	SSID         string
	SSIDErr      error
}

// SavedSSID reads the name of the saved Wi-Fi network (0x0104), "" when none is saved. The reply
// is not kept, as it may also hold the password.
func (s *Session) SavedSSID(ctx context.Context) (string, error) {
	if _, err := s.current(); err != nil {
		return "", err
	}
	frame, err := s.request(ctx, 0x104, nil, s.timings.Response)
	if err != nil {
		return "", err
	}
	if len(frame.Payload) == 0 {
		return "", nil
	}
	value, err := frame.Value(0x104)
	if err != nil {
		return "", err
	}
	return parseSavedSSID(value)
}

// ReadStored reads the stored settings, without changing any. A value that could not be read keeps
// its error, as do both without a probed mat. Firmware, bootloader and factory state are those of
// the probe.
func (s *Session) ReadStored(ctx context.Context) Stored {
	id, err := s.current()
	if err != nil {
		return Stored{ServerErr: err, SSIDErr: err}
	}
	stored := Stored{Firmware: id.FirmwareVersion, Bootloader: id.BootloaderVersion, FactoryState: id.FactoryState}
	stored.Server, stored.ServerErr = s.ReadServer(ctx)
	stored.SSID, stored.SSIDErr = s.SavedSSID(ctx)
	return stored
}

// Lines are the log lines of the settings, each naming the stage they were read at.
func (s Stored) Lines(stage string) []string {
	state := "not reported"
	if s.FactoryState != nil {
		state = fmt.Sprint(*s.FactoryState)
	}
	var server string
	switch {
	case errors.Is(s.ServerErr, ErrServerUnsupported):
		server = "this firmware cannot report it"
	case s.ServerErr != nil:
		server = "could not be read: " + s.ServerErr.Error()
	case s.Server.Host == nil:
		server = "not set"
	default:
		server = fmt.Sprintf("%q over %s", *s.Server.Host, s.Server.Transport)
	}
	var wifi string
	switch {
	case s.SSIDErr != nil:
		wifi = "could not be read: " + s.SSIDErr.Error()
	case s.SSID == "":
		wifi = "not set"
	default:
		wifi = fmt.Sprintf("%q", s.SSID)
	}
	prefix := "Stored on the mat (" + stage + "): "
	return []string{
		fmt.Sprintf("%sfirmware %d, bootloader %d, factory state %s (as reported at the probe)", prefix, s.Firmware, s.Bootloader, state),
		prefix + "server " + server,
		prefix + "Wi-Fi network " + wifi,
	}
}
