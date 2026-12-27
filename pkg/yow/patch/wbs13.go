package patch

import "errors"

// Where the WBS13 application is linked to run.
const wbs13Base = 0x08008000

// inspectWBS13 checks WBS13's 88-byte TLV header container.
//
// yow:mirror bridge/src/yow_bridge/firmware/__init__.py#inspect_wbs13
func (c Checker) inspectWBS13(data []byte) (uint32, error) {
	p, n := c.Recipe, uint64(len(data))
	if u16(data, 0) != 1 || u16(data, 2) != 80 {
		return 0, errors.New("Invalid WBS13 container header")
	}
	if u32(data, 84) != crc(data[:84]) {
		return 0, errors.New("WBS13 header CRC mismatch")
	}
	offset := uint64(88)
	for i, kind := range [4]uint16{1, 4, 12, 13} {
		at := 4 + 20*i
		start, size := uint64(u32(data, at+4)), uint64(u32(data, at+8))
		if u16(data, at) != kind || u16(data, at+2) != 16 || start != offset || size == 0 || size%4 != 0 ||
			start+size > n || crc(data[start:start+size]) != u32(data, at+12) {
			return 0, errors.New("WBS13 component layout/CRC invalid")
		}
		offset += size
		if i == 0 {
			continue
		}
		if i > len(p.Resources) {
			return 0, errors.New("WBS13 bootloader/radio differs from model baseline")
		}
		e := p.Resources[i-1]
		if uint32(kind) != e.Type || int(size) != e.Size || u32(data, at+16) != e.Version || digest(data[start:start+size]) != e.SHA256 {
			return 0, errors.New("WBS13 bootloader/radio differs from model baseline")
		}
	}
	if offset != n {
		return 0, errors.New("WBS13 container has trailing bytes")
	}
	start, size, version := int(u32(data, 8)), int(u32(data, 12)), u32(data, 20)
	stack, reset := u32(data, start), u32(data, start+4)
	at, target := p.RuntimeVersionOffset, uint64(reset&^1)
	if version == 0 || version > 0xFFFFFF || stack != p.StackPointer ||
		reset&1 == 0 || target < wbs13Base || target >= wbs13Base+uint64(size) ||
		size > p.ApplicationMaxSize ||
		at < start || at > start+size-4 ||
		u32(data, at) != version ||
		u32(data, start+size-4) != version {
		return 0, errors.New("WBS13 application identity/version/bounds mismatch")
	}
	return version, nil
}
