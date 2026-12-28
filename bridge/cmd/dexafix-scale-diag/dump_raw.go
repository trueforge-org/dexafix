package main

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
)

const dumpRawMagic = "DXFDUMP1"

// writeRawCapture writes the versioned raw container: the 8-byte magic,
// a big-endian section count, then for each section its big-endian length
// followed by its exact bytes.
func writeRawCapture(out io.Writer, sections [][]byte) error {
	if len(sections) > dumpMaxSections {
		return errors.New("raw capture has too many sections")
	}
	header := make([]byte, 0, len(dumpRawMagic)+4)
	header = append(header, dumpRawMagic...)
	header = binary.BigEndian.AppendUint32(header, uint32(len(sections)))
	if _, err := out.Write(header); err != nil {
		return err
	}
	for _, section := range sections {
		if len(section) > dumpMaxBytes {
			return errors.New("raw capture section is too large")
		}
		length := binary.BigEndian.AppendUint32(nil, uint32(len(section)))
		if _, err := out.Write(length); err != nil {
			return err
		}
		if _, err := out.Write(section); err != nil {
			return err
		}
	}
	return nil
}

// saveRawCapture creates a new owner-only file without overwriting an
// existing path and writes the raw sections into it.
func saveRawCapture(path string, sections [][]byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	writeErr := writeRawCapture(file, sections)
	return errors.Join(writeErr, file.Close())
}
