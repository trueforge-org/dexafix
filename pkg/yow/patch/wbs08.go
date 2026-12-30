package patch

import "errors"

// The known WBS08 stock container, accepted on its own when no recipe is loaded.
const (
	wbs08StockVersion = 3201
	wbs08StockSize    = 1325892
	wbs08StockSHA256  = "35eb494c028cb98df81d72a12e0df1f00890d1807287b41e36993829e4e1b784"
)

// wbs08Stock is the image identity a recipe-less WBS08 inspection accepts.
type wbs08Stock struct {
	Version uint32
	Size    int
	SHA256  string
}

var wbs08KnownStock = wbs08Stock{Version: wbs08StockVersion, Size: wbs08StockSize, SHA256: wbs08StockSHA256}

// wbs08Sections validates the WBS08 container structure and every CRC (preamble, inner header, the
// four section records and the whole-file trailer) and returns the section records in the fixed order
// application, bootloader, Wi-Fi, Broadcom BT. It checks no image identity, so both the stock image
// and a recipe's patched output pass. The image is untrusted: every offset is bounds-checked.
func wbs08Sections(data []byte) ([4]section, error) {
	var records [4]section
	n := len(data)
	if n < minSize {
		return records, errors.New("WBS08 image is too short")
	}
	if uint64(u32(data, 0)) != uint64(n) || u32(data, 4) != 1 || u32(data, 8) == 0 || u32(data, 8) > 0xFFFFFF {
		return records, errors.New("Invalid WBS08 container header")
	}
	if u32(data, 0x28) != crc(data[:0x28]) {
		return records, errors.New("WBS08 preamble CRC mismatch")
	}
	if u16(data, 0x2C) != 1 || u16(data, 0x2E) != 80 {
		return records, errors.New("Invalid WBS08 inner header")
	}
	if u32(data, 0x80) != crc(data[0x2C:0x80]) {
		return records, errors.New("WBS08 inner header CRC mismatch")
	}
	offset := uint64(0x84)
	for i, kind := range [4]uint16{1, 4, 13, 14} {
		at := 0x30 + 20*i
		records[i] = section{uint32(u16(data, at)), u32(data, at+4), u32(data, at+8), u32(data, at+12), u32(data, at+16)}
		r := records[i]
		start, size := uint64(r.start), uint64(r.size)
		if u16(data, at) != kind || u16(data, at+2) != 16 || start != offset || size == 0 ||
			start+size > uint64(n-4) || crc(data[start:start+size]) != r.crc {
			return records, errors.New("WBS08 section layout/CRC invalid")
		}
		offset += size
	}
	if offset != uint64(n-4) {
		return records, errors.New("WBS08 container has trailing bytes")
	}
	app := records[0]
	if u32(data, 0x08) != app.detail || u32(data, 0x0C) != app.start || u32(data, 0x10) != app.size || u32(data, 0x14) != app.crc {
		return records, errors.New("WBS08 application record differs from preamble")
	}
	if u32(data, n-4) != crc(data[:n-4]) {
		return records, errors.New("WBS08 trailer CRC mismatch")
	}
	return records, nil
}

// inspectWBS08Stock checks the stock WBS08 image when no recipe is loaded.
func inspectWBS08Stock(data []byte) (Report, error) {
	return inspectWBS08(data, wbs08KnownStock)
}

// inspectWBS08 validates the container and accepts only the given stock identity. It is read-only: the
// recipe-less path never patches or repairs.
func inspectWBS08(data []byte, stock wbs08Stock) (Report, error) {
	records, err := wbs08Sections(data)
	if err != nil {
		return Report{}, err
	}
	version, h := records[0].detail, digest(data)
	if version != stock.Version || len(data) != stock.Size || h != stock.SHA256 {
		return Report{}, errors.New("WBS08 image is not the known stock v3201 image")
	}
	return Report{Model: "WBS08", Version: version, Size: len(data), SHA256: h, Bootloader: records[1].detail, Class: KnownStock}, nil
}

// inspectWBS08Container validates the container against the recipe: the structure and CRCs, and the
// three non-application sections (bootloader, Wi-Fi, Broadcom BT) against the recipe's resources, as a
// WBS13 image is checked against its baseline. It returns the application version. The stock image and
// the recipe's patched output both pass; the caller classifies by hash.
func (c Checker) inspectWBS08Container(data []byte) (uint32, error) {
	records, err := wbs08Sections(data)
	if err != nil {
		return 0, err
	}
	for i, kind := range [3]uint16{4, 13, 14} {
		if i >= len(c.Recipe.Resources) {
			return 0, errors.New("WBS08 bootloader/radio differs from model baseline")
		}
		e, r := c.Recipe.Resources[i], records[i+1]
		if uint32(kind) != e.Type || int(r.size) != e.Size || r.detail != e.Version ||
			digest(data[r.start:r.start+r.size]) != e.SHA256 {
			return 0, errors.New("WBS08 bootloader/radio differs from model baseline")
		}
	}
	return records[0].detail, nil
}
