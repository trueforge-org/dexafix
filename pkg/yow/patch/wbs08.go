package patch

import "errors"

// The known WBS08 stock container and the only image accepted for this detection-only model.
const (
	wbs08StockVersion = 3201
	wbs08StockSize    = 1325892
	wbs08StockSHA256  = "35eb494c028cb98df81d72a12e0df1f00890d1807287b41e36993829e4e1b784"
)

// wbs08Stock is the image identity a WBS08 inspection accepts.
type wbs08Stock struct {
	Version uint32
	Size    int
	SHA256  string
}

var wbs08KnownStock = wbs08Stock{Version: wbs08StockVersion, Size: wbs08StockSize, SHA256: wbs08StockSHA256}

// inspectWBS08Stock checks the stock WBS08 image without a recipe.
func inspectWBS08Stock(data []byte) (Report, error) {
	return inspectWBS08(data, wbs08KnownStock)
}

// inspectWBS08 validates the WBS08 container and accepts only the exact expected stock image. It is
// read-only: WBS08 has no recipe yet and is never patched or repaired here.
func inspectWBS08(data []byte, stock wbs08Stock) (Report, error) {
	n := len(data)
	if n < minSize {
		return Report{}, errors.New("WBS08 image is too short")
	}
	version := u32(data, 0x08)
	if uint64(u32(data, 0)) != uint64(n) || u32(data, 4) != 1 || version == 0 || version > 0xFFFFFF {
		return Report{}, errors.New("Invalid WBS08 container header")
	}
	if u32(data, 0x28) != crc(data[:0x28]) {
		return Report{}, errors.New("WBS08 preamble CRC mismatch")
	}
	if u16(data, 0x2C) != 1 || u16(data, 0x2E) != 80 {
		return Report{}, errors.New("Invalid WBS08 inner header")
	}
	if u32(data, 0x80) != crc(data[0x2C:0x80]) {
		return Report{}, errors.New("WBS08 inner header CRC mismatch")
	}
	var records [4]section
	offset := uint64(0x84)
	for i, kind := range [4]uint16{1, 4, 13, 14} {
		at := 0x30 + 20*i
		records[i] = section{uint32(u16(data, at)), u32(data, at+4), u32(data, at+8), u32(data, at+12), u32(data, at+16)}
		r := records[i]
		start, size := uint64(r.start), uint64(r.size)
		if u16(data, at) != kind || u16(data, at+2) != 16 || start != offset || size == 0 ||
			start+size > uint64(n-4) || crc(data[start:start+size]) != r.crc {
			return Report{}, errors.New("WBS08 section layout/CRC invalid")
		}
		offset += size
	}
	if offset != uint64(n-4) {
		return Report{}, errors.New("WBS08 container has trailing bytes")
	}
	app := records[0]
	if u32(data, 0x08) != app.detail || u32(data, 0x0C) != app.start || u32(data, 0x10) != app.size || u32(data, 0x14) != app.crc {
		return Report{}, errors.New("WBS08 application record differs from preamble")
	}
	if u32(data, n-4) != crc(data[:n-4]) {
		return Report{}, errors.New("WBS08 trailer CRC mismatch")
	}
	h := digest(data)
	if version != stock.Version || n != stock.Size || h != stock.SHA256 {
		return Report{}, errors.New("WBS08 image is not the known stock v3201 image")
	}
	return Report{Model: "WBS08", Version: version, Size: n, SHA256: h, Bootloader: records[1].detail, Class: KnownStock}, nil
}
