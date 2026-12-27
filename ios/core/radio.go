package core

// The Bluetooth LE of the phone. The app implements Radio and Peripheral over CoreBluetooth; this
// package calls them from its own threads, one blocking call each, and is called back through the
// sinks. The order of the steps, their time limits and the refusals are those of pkg/yow/bridge/ble,
// the same code as on the desktop.
//
// Rules for an implementation:
//   - A method blocks until the system answered or refused. Do not block the queue that delivers the
//     delegate callbacks of CoreBluetooth while waiting for them.
//   - Disconnect (and CancelConnect) must make every call that still waits for that device return.
//   - A []byte is only valid during the call it is passed to: copy it to keep it.
//   - A call that is given up on here (a time limit) may still return later; its result is dropped.

// Radio finds scales and connects to them.
type Radio interface {
	// StartScan starts to report advertisements to sink until StopScan. serviceUUIDs are those of
	// the scales, separated by commas. Scan without a service filter: some scales advertise only a
	// name, and the sink drops what is no scale.
	StartScan(serviceUUIDs string, sink *ScanSink) error
	StopScan()
	// Connect connects a device that the last scan reported and returns once the link is up.
	// events is told when the link is lost.
	Connect(deviceID string, events *LinkEvents) (Peripheral, error)
	// CancelConnect gives up a Connect that did not return in time (cancelPeripheralConnection).
	CancelConnect(deviceID string)
}

// Peripheral is a connected device.
type Peripheral interface {
	// Discover discovers those of the services (separated by commas) that the device has, with their
	// characteristics.
	Discover(serviceUUIDs string) error
	// Services are the UUIDs of the discovered services, separated by commas.
	Services() string
	// HasCharacteristic reports whether a discovered service has a characteristic.
	HasCharacteristic(service, characteristic string) bool
	// MTU is the ATT MTU: maximumWriteValueLength(for: .withoutResponse) plus 3. The length for
	// .withResponse is not it: iOS answers that with its limit for long writes.
	MTU() int
	// Subscribe turns notifications on and returns once the device agreed.
	Subscribe(service, characteristic string, sink *NotifySink) error
	// Write is one write with response.
	Write(service, characteristic string, data []byte) error
	// Disconnect ends the link.
	Disconnect()
}

// Listener is told what happens. Its methods are called one at a time from a thread of this package,
// never while the bridge holds a lock, so they may call the Bridge; they are not on the main thread.
type Listener interface {
	// StateChanged gives the new StateJSON. Changes that come quickly are combined.
	StateChanged(json string)
	// Log is one line of the bridge's log. It never holds a secret.
	Log(line string)
	// KeepAwake is true while a firmware transfer runs: the app must stay in the foreground and the
	// phone awake (isIdleTimerDisabled) until it is false again.
	KeepAwake(on bool)
}
