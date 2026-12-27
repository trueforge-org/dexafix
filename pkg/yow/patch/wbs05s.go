package patch

import (
	"errors"
	"fmt"
)

// inspectWBS05S checks the later Body+ container: a marker, tagged section records with an end
// marker, a header CRC and a trailing hash that is not the vendor's.
//
// yow:mirror bridge/src/yow_bridge/firmware/__init__.py#inspect_wbs05s
func (c Checker) inspectWBS05S(data []byte) (uint32, error) {
	p, n := c.Recipe, uint64(len(data))
	if u32(data, 0) != 0x00600001 {
		return 0, errors.New("Invalid WBS05S container header")
	}
	if u32(data, 0x64) != crc(data[:0x64]) {
		return 0, errors.New("WBS05S header CRC mismatch")
	}
	names := map[uint32]string{0x100001: "app", 0x100004: "bl", 0x10000D: "wifi", 0x10000E: "bt"}
	sections := map[string]section{}
	var resources []section // the sections other than the application, in container order
	var end uint32
	hasEnd := false
	for offset := 0x04; offset+4 <= 0x64; {
		tag := u32(data, offset)
		if tag == 0x000C000A { // the 16-byte end marker
			end, hasEnd = u32(data, offset+4), true
			offset += 16
			continue
		}
		s := section{tag, u32(data, offset+4), u32(data, offset+8), u32(data, offset+12), u32(data, offset+16)}
		name, known := names[tag]
		if !known {
			return 0, errors.New("Unknown WBS05S section tag")
		}
		if _, dup := sections[name]; dup {
			// One record per section, so no second record can stand in for one the bootloader reads.
			return 0, errors.New("Duplicate WBS05S section record")
		}
		start, size := uint64(s.start), uint64(s.size)
		if start < 0x68 || size == 0 || start+size > n || crc(data[start:start+size]) != s.crc {
			return 0, fmt.Errorf("WBS05S %s section bounds/CRC invalid", name)
		}
		sections[name] = s
		if name != "app" {
			resources = append(resources, s)
		}
		offset += 20
	}
	if !hasEnd || len(sections) != len(names) {
		return 0, errors.New("WBS05S container is missing sections")
	}
	app := sections["app"]
	version := app.detail
	if app.start != 0x68 || u32(data, 0x10) != app.crc || u32(data, 0x68) != p.StackPointer || u32(data, 0x6C)&1 == 0 ||
		u32(data, int(app.start)+int(app.size)-4) != version || version == 0 || version > 0xFFFFFF {
		return 0, errors.New("WBS05S application identity/version mismatch")
	}
	bt := sections["bt"]
	if uint64(bt.start)+uint64(bt.size) != uint64(end) || uint64(end)+64 > n {
		return 0, errors.New("WBS05S container end/hash bounds invalid")
	}
	if len(resources) != len(p.Resources) {
		return 0, errors.New("WBS05S resource count differs from model baseline")
	}
	for i, s := range resources {
		e := p.Resources[i]
		if s.kind != e.Type || int(s.size) != e.Size || s.detail != e.Version ||
			digest(data[s.start:uint64(s.start)+uint64(s.size)]) != e.SHA256 {
			return 0, errors.New("WBS05S radio/bootloader differs from model baseline")
		}
	}
	return version, nil
}
