//go:build linux || darwin

package main

import (
	"errors"
	"io"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

const serialWritePoll = time.Second

type unixSerialPort struct {
	fd       int
	deadline time.Time
}

func openPlatformSerial(path string, baud int) (serialPort, error) {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	if err := configureSerial(fd, baud); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	return &unixSerialPort{fd: fd}, nil
}

func (p *unixSerialPort) SetReadDeadline(t time.Time) error {
	p.deadline = t
	return nil
}

func (p *unixSerialPort) Read(buf []byte) (int, error) {
	if len(buf) == 0 {
		return 0, nil
	}
	for {
		timeout := -1
		if !p.deadline.IsZero() {
			remaining := time.Until(p.deadline)
			if remaining <= 0 {
				return 0, os.ErrDeadlineExceeded
			}
			ms := int64(remaining / time.Millisecond)
			if remaining%time.Millisecond != 0 {
				ms++
			}
			if ms > 1<<30 {
				ms = 1 << 30
			}
			timeout = int(ms)
		}
		fds := []unix.PollFd{{Fd: int32(p.fd), Events: unix.POLLIN}}
		ready, err := unix.Poll(fds, timeout)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if ready == 0 {
			continue
		}
		if fds[0].Revents&unix.POLLIN != 0 {
			n, err := unix.Read(p.fd, buf)
			if errors.Is(err, unix.EINTR) || errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK) {
				continue
			}
			if err != nil {
				return 0, err
			}
			if n == 0 {
				return 0, io.EOF
			}
			return n, nil
		}
		if fds[0].Revents&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) != 0 {
			return 0, io.EOF
		}
	}
}

func (p *unixSerialPort) Write(data []byte) (int, error) {
	total := 0
	for len(data) > 0 {
		fds := []unix.PollFd{{Fd: int32(p.fd), Events: unix.POLLOUT}}
		ready, err := unix.Poll(fds, int(serialWritePoll/time.Millisecond))
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return total, err
		}
		if ready == 0 {
			return total, os.ErrDeadlineExceeded
		}
		if fds[0].Revents&unix.POLLOUT == 0 {
			if fds[0].Revents&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) != 0 {
				return total, io.ErrClosedPipe
			}
			continue
		}
		n, err := unix.Write(p.fd, data)
		if errors.Is(err, unix.EINTR) || errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK) {
			continue
		}
		if err != nil {
			return total, err
		}
		if n == 0 {
			return total, io.ErrShortWrite
		}
		total += n
		data = data[n:]
	}
	return total, nil
}

func (p *unixSerialPort) Close() error {
	return unix.Close(p.fd)
}
