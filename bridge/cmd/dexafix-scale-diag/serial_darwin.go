package main

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// iosSIOSpeed is Darwin's IOSSIOSPEED ioctl, best-effort for USB serial
// adapters that need it for rates above their standard list.
const iosSIOSpeed = 0x80045402

func configureSerial(fd, baud int) error {
	if !serialBaudAllowed(baud) {
		return fmt.Errorf("unsupported serial baud %d", baud)
	}
	t, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if err != nil {
		return err
	}
	t.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON | unix.IXOFF | unix.IXANY
	t.Oflag &^= unix.OPOST
	t.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	t.Cflag &^= unix.CSIZE | unix.PARENB | unix.CSTOPB | unix.CRTSCTS
	t.Cflag |= unix.CS8 | unix.CLOCAL | unix.CREAD
	t.Cc[unix.VMIN] = 1
	t.Cc[unix.VTIME] = 0
	t.Ispeed = uint64(baud)
	t.Ospeed = uint64(baud)
	if err := unix.IoctlSetTermios(fd, unix.TIOCSETA, t); err != nil {
		return err
	}
	_ = unix.IoctlSetInt(fd, iosSIOSpeed, baud)
	return nil
}
