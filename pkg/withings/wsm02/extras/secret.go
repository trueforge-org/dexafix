package matextras

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

const redacted = "[redacted]"

// Password is a Wi-Fi password. Every fmt verb prints it as [redacted].
type Password string

// Format implements fmt.Formatter.
func (Password) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, redacted) }

// BluetoothKey is the key a mat's Bluetooth login uses (its kl_secret), 16 bytes written as 32
// lower-case hex digits. Every fmt verb prints it as [redacted]; Hex gives the value to store.
type BluetoothKey [16]byte

// ErrBluetoothKey is returned for text that is not 32 hex digits, and for an all-zero key.
var ErrBluetoothKey = errors.New("matextras: a Bluetooth key is 32 hex digits, not all zero")

// ParseBluetoothKey reads a stored key.
func ParseBluetoothKey(s string) (BluetoothKey, error) {
	var k BluetoothKey
	raw, err := hex.DecodeString(s)
	if err != nil || len(raw) != len(k) {
		return k, ErrBluetoothKey
	}
	copy(k[:], raw)
	if k == (BluetoothKey{}) {
		return k, ErrBluetoothKey
	}
	return k, nil
}

// Hex returns the key as 32 lower-case hex digits.
func (k BluetoothKey) Hex() string { return hex.EncodeToString(k[:]) }

// Format implements fmt.Formatter.
func (BluetoothKey) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, redacted) }
