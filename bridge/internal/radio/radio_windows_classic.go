//go:build windows

package radio

// Bluetooth Classic on Windows: the RFCOMM socket of Winsock, and the device search of
// bluetoothapis.h. YOW has none, so this is our own. The user pairs in Windows Settings when Windows
// asks for it.

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"runtime"
	"sync"
	"time"
	"unsafe"

	win "golang.org/x/sys/windows" // windows is a constant of this package

	bridgeclassic "github.com/trueforge-org/dexafix/pkg/yow/bridge/classic"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

func classicRadio(logf func(string, ...any)) scale.Backend {
	return &bridgeclassic.Backend{Radio: winsock{}, Logf: logf}
}

var (
	bthprops        = win.NewLazySystemDLL("bthprops.cpl")
	findFirstDevice = bthprops.NewProc("BluetoothFindFirstDevice")
	findNextDevice  = bthprops.NewProc("BluetoothFindNextDevice")
	findDeviceClose = bthprops.NewProc("BluetoothFindDeviceClose")
	findFirstRadio  = bthprops.NewProc("BluetoothFindFirstRadio")
	findRadioClose  = bthprops.NewProc("BluetoothFindRadioClose")
)

// BLUETOOTH_DEVICE_SEARCH_PARAMS
type searchParams struct {
	size          uint32
	authenticated int32
	remembered    int32
	unknown       int32
	connected     int32
	inquiry       int32
	multiplier    uint8
	radio         win.Handle
}

// hasRadio says whether there is a Bluetooth radio that is on: a search without one only finds
// nothing.
func hasRadio() bool {
	params := struct{ size uint32 }{4} // BLUETOOTH_FIND_RADIO_PARAMS
	var radio win.Handle
	find, _, _ := findFirstRadio.Call(uintptr(unsafe.Pointer(&params)), uintptr(unsafe.Pointer(&radio)))
	if find == 0 {
		return false
	}
	_, _, _ = findRadioClose.Call(find)
	_ = win.CloseHandle(radio)
	return true
}

func searchDevices(inquiry byte, each func([]byte)) error {
	for _, proc := range []*win.LazyProc{findFirstDevice, findNextDevice, findDeviceClose, findFirstRadio, findRadioClose} {
		if err := proc.Find(); err != nil {
			return err
		}
	}
	if !hasRadio() {
		return errors.New("Turn on Bluetooth in Windows Settings")
	}
	params := searchParams{authenticated: 1, remembered: 1, connected: 1, multiplier: inquiry}
	if inquiry != 0 {
		params.unknown, params.inquiry = 1, 1
	}
	params.size = uint32(unsafe.Sizeof(params))
	// uint64 keeps the alignment of the structure.
	var info [deviceInfoSize / 8]uint64
	raw := unsafe.Slice((*byte)(unsafe.Pointer(&info)), deviceInfoSize)
	binary.LittleEndian.PutUint32(raw, deviceInfoSize)
	find, _, err := findFirstDevice.Call(uintptr(unsafe.Pointer(&params)), uintptr(unsafe.Pointer(&info)))
	if find == 0 {
		if errors.Is(err, win.ERROR_NO_MORE_ITEMS) {
			return nil
		}
		return err
	}
	defer func() { _, _, _ = findDeviceClose.Call(find) }()
	for {
		each(raw)
		more, _, err := findNextDevice.Call(find, uintptr(unsafe.Pointer(&info)))
		if more == 0 {
			if errors.Is(err, win.ERROR_NO_MORE_ITEMS) {
				return nil
			}
			return err
		}
	}
}

type winsock struct{}

var _ bridgeclassic.Radio = winsock{}

func (winsock) Scan(ctx context.Context, found func(bridgeclassic.Device)) error {
	return scanDevices(ctx, searchDevices, time.Now, found)
}

// The Serial Port service class, 00001101-0000-1000-8000-00805F9B34FB.
var serialPort = win.GUID{Data1: 0x1101, Data3: 0x1000, Data4: [8]byte{0x80, 0x00, 0x00, 0x80, 0x5f, 0x9b, 0x34, 0xfb}}

var startWinsock = sync.OnceValue(func() error {
	var data win.WSAData
	return win.WSAStartup(0x202, &data)
})

// Open connects an RFCOMM socket. With port 0 and a service class, Windows does the service lookup
// (SDP) itself.
func (winsock) Open(ctx context.Context, address string) (bridgeclassic.Conn, error) {
	device, err := parseAddress(address)
	if err != nil {
		return nil, err
	}
	if err := startWinsock(); err != nil {
		return nil, fmt.Errorf("Windows Sockets did not start: %w", err)
	}
	socket, err := win.Socket(win.AF_BTH, win.SOCK_STREAM, win.BTHPROTO_RFCOMM)
	if err != nil {
		return nil, fmt.Errorf("Windows has no Bluetooth socket: %w", err)
	}
	// connect blocks; closing the socket is what cancels it.
	done := make(chan error, 1)
	go func() {
		done <- win.Connect(socket, &win.SockaddrBth{BtAddr: device, ServiceClassId: serialPort})
	}()
	select {
	case err = <-done:
		if err == nil {
			return &socketConn{socket: socket}, nil
		}
		_ = win.Closesocket(socket)
		return nil, &scale.Error{Kind: scale.ConnectionError, Message: fmt.Sprintf(
			"Windows could not open the scale's serial connection (%v). Put the scale in setup mode and, if Windows asks "+
				"for it, pair it in Settings under Bluetooth & devices; then scan and connect again.", err)}
	case <-ctx.Done():
		_ = win.Closesocket(socket)
		return nil, ctx.Err()
	}
}

// socketConn reads and writes with overlapped calls, so that Close can cancel them.
type socketConn struct {
	socket  win.Handle
	pending sync.WaitGroup

	mu     sync.Mutex
	closed bool
}

var _ bridgeclassic.Conn = (*socketConn)(nil)

var errSocketClosed = errors.New("the Bluetooth socket is closed")

// The wait for cancelled calls before the socket is closed under them.
const cancelWait = 2 * time.Second

// WSAEDISCON: the scale closed the channel.
const errDisconnected = win.Errno(10101)

// transfer starts one WSARecv or WSASend and waits for it.
func (c *socketConn) transfer(p []byte, send bool) (int, error) {
	event, err := win.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = win.CloseHandle(event) }()
	// What Windows writes to later must not move.
	op := &struct {
		overlapped   win.Overlapped
		count, flags uint32
	}{overlapped: win.Overlapped{HEvent: event}}
	var pin runtime.Pinner
	defer pin.Unpin()
	pin.Pin(op)
	pin.Pin(&p[0])
	buf := win.WSABuf{Len: uint32(len(p)), Buf: &p[0]}

	// Under the lock, so that Close cancels every call that was started.
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return 0, errSocketClosed
	}
	if send {
		err = win.WSASend(c.socket, &buf, 1, &op.count, 0, &op.overlapped, nil)
	} else {
		err = win.WSARecv(c.socket, &buf, 1, &op.count, &op.flags, &op.overlapped, nil)
	}
	if err != nil && !errors.Is(err, win.ERROR_IO_PENDING) {
		c.mu.Unlock()
		return 0, err
	}
	c.pending.Add(1)
	c.mu.Unlock()
	defer c.pending.Done()

	if _, err := win.WaitForSingleObject(event, win.INFINITE); err != nil {
		return 0, err
	}
	err = win.WSAGetOverlappedResult(c.socket, &op.overlapped, &op.count, false, &op.flags)
	return int(op.count), err
}

func (c *socketConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	n, err := c.transfer(p, false)
	switch {
	case errors.Is(err, errDisconnected), err == nil && n == 0:
		return 0, io.EOF
	case err != nil:
		return 0, err
	}
	return n, nil
}

func (c *socketConn) Write(p []byte) (int, error) {
	sent := 0
	for sent < len(p) {
		n, err := c.transfer(p[sent:], true)
		sent += n
		if err != nil {
			return sent, err
		}
		if n == 0 {
			return sent, io.ErrShortWrite
		}
	}
	return sent, nil
}

// Close cancels the calls that wait, then closes the socket.
func (c *socketConn) Close() error {
	c.mu.Lock()
	c.closed = true
	// Fails when nothing waits, which is as good.
	_ = win.CancelIoEx(c.socket, nil)
	c.mu.Unlock()
	done := make(chan struct{})
	go func() {
		c.pending.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(cancelWait):
	}
	return win.Closesocket(c.socket)
}

// MaxWrite is the biggest packet of a scale: Windows splits the stream itself.
func (c *socketConn) MaxWrite() int { return 516 }
