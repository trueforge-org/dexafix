package patch

import (
	"errors"
	"fmt"
)

// The default internal-flash ceiling; WBS06 is a 512 KB part.
const defaultFlashLimit = 0x80000

type section struct {
	kind, start, size, crc, detail uint32
}

// inspectLegacy checks the four-section container. It returns the version and whether the image is an
// older stock image.
//
// yow:mirror bridge/src/yow_bridge/firmware/__init__.py#inspect
func (c Checker) inspectLegacy(data []byte, h string) (uint32, bool, error) {
	p, n := c.Recipe, len(data)
	stock, isStock := c.Stock[h]
	if uint64(u32(data, 0)) != uint64(n) || u32(data, 4) != 1 || u32(data, 0x2C) != 0x500001 {
		return 0, false, errors.New("Invalid container header")
	}
	if u32(data, 0x28) != crc(data[:0x28]) || u32(data, 0x80) != crc(data[0x2C:0x80]) || u32(data, n-4) != crc(data[:n-4]) {
		return 0, false, errors.New("Container CRC mismatch")
	}
	version := u32(data, 8)
	if version == 0 || version > 0xFFFFFF {
		return 0, false, errors.New("Invalid firmware version")
	}
	var records [4]section
	for i := range records {
		at := 0x30 + 20*i
		records[i] = section{u32(data, at), u32(data, at+4), u32(data, at+8), u32(data, at+12), u32(data, at+16)}
	}
	for i, r := range records {
		end := uint64(n - 4)
		if i < 3 {
			end = uint64(records[i+1].start)
		}
		start, size := uint64(r.start), uint64(r.size)
		if r.kind != uint32(0x100001+i) || start < 0x84 || size == 0 || start+size > end || end > uint64(n-4) ||
			crc(data[start:end]) != r.crc {
			return 0, false, fmt.Errorf("Section %d bounds/CRC invalid", i+1)
		}
		if i == 0 {
			continue
		}
		if i > len(p.Resources) {
			return 0, false, errors.New("Radio/bootloader differs from model baseline")
		}
		expected := p.Resources[i-1]
		if older, ok := stock.Resources[i-1]; ok {
			expected = older
		}
		if int(r.size) != expected.Size || r.detail != expected.Version || digest(data[start:start+size]) != expected.SHA256 {
			return 0, false, errors.New("Radio/bootloader differs from model baseline")
		}
	}
	app, boot := records[0], records[3]
	appEnd := int(app.start) + int(app.size)
	if app.start != 0x84 || app.detail != version || u32(data, appEnd-4) != version || u32(data, 0x84) != p.StackPointer {
		return 0, false, errors.New("Application identity/version mismatch")
	}
	limit := uint64(p.FlashLimit)
	if limit == 0 {
		limit = defaultFlashLimit
	}
	reset := u32(data, 0x88)
	if target := uint64(reset &^ 1); uint64(app.size)+0x4000 > limit || target < 0x4000 || target >= uint64(app.size)+0x4000 || reset&1 == 0 {
		return 0, false, errors.New("Application flash bounds/reset vector invalid")
	}
	at, want := p.ExpansionAt-4, version
	switch {
	case isStock:
		at, want = stock.RuntimeVersionOffset, stock.Version
	case p.RuntimeVersion != nil:
		want = *p.RuntimeVersion
	}
	if at < 0 || at > n-4 || u32(data, at) != want || (isStock && version != stock.Version) ||
		u32(data, int(boot.start)+int(boot.size)-4) != p.Bootloader {
		return 0, false, errors.New("Runtime or bootloader version differs")
	}
	if u32(data, 0x18) != records[1].start || u32(data, 0x1C) != records[1].size ||
		u32(data, 0x20) != records[2].start || u32(data, 0x24) != records[2].size {
		return 0, false, errors.New("Legacy radio offsets mismatch")
	}
	if u32(data, 0x10) != app.size || u32(data, 0x14) != app.crc {
		return 0, false, errors.New("Legacy application size/CRC mismatch")
	}
	return version, isStock, nil
}
