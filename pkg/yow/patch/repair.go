package patch

import (
	"errors"
	"slices"
)

var errLayout = errors.New("Image layout cannot be read")

// application finds the application section of an image of a model (YOW's key).
func application(data []byte, key string) (start, size int, err error) {
	// header is where the application starts; limit where it must have ended.
	var header, at int
	if len(data) < minSize {
		return 0, 0, errLayout
	}
	limit := uint64(len(data))
	switch key {
	case "WBS13":
		header, at = 88, 8
	case "WBS05S":
		header, at = 0x68, 0x08
		if u32(data, 4) != 0x100001 {
			return 0, 0, errLayout
		}
	default:
		header, at = 0x84, 0x34
		// The next section: the application's checksum runs up to it.
		next := uint64(u32(data, 0x48))
		if next > limit-4 {
			return 0, 0, errLayout
		}
		limit = next
	}
	n := uint64(u32(data, at+4))
	if u32(data, at) != uint32(header) || n < 4 || uint64(header)+n > limit {
		return 0, 0, errLayout
	}
	return header, int(n), nil
}

// Repair returns a copy of the image with the checksums recomputed that a change of the application
// makes stale. It changes nothing else, and the checksums of the other sections stay as they are.
func Repair(image []byte, model string) ([]byte, error) {
	p, err := profileOf(model)
	if err != nil {
		return nil, err
	}
	start, size, err := application(image, p.YOWKey)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(image)
	checksums(out, p.YOWKey, start, size)
	return out, nil
}

// checksums recomputes them in place; start and size are what application found.
func checksums(out []byte, key string, start, size int) {
	switch key {
	case "WBS13":
		put32(out, 16, crc(out[start:start+size]))
		put32(out, 84, crc(out[:84]))
	case "WBS05S":
		// The application record's CRC is at 0x10. The 64-byte trailer is left alone, as YOW's
		// recipes leave it.
		put32(out, 0x10, crc(out[start:start+size]))
		put32(out, 0x64, crc(out[:0x64]))
	default:
		sum := crc(out[start:u32(out, 0x48)])
		put32(out, 0x3C, sum)
		put32(out, 0x14, sum)
		put32(out, 0x28, crc(out[:0x28]))
		put32(out, 0x80, crc(out[0x2C:0x80]))
		put32(out, len(out)-4, crc(out[:len(out)-4]))
	}
}
