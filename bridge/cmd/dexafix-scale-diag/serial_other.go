//go:build windows || (!linux && !darwin)

package main

func openPlatformSerial(path string, baud int) (serialPort, error) {
	return nil, errSerialUnsupported
}
