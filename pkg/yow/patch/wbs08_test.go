package patch

import (
	"encoding/binary"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
)

func wantWBS08Error(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Errorf("error %v, want %q", err, part)
	}
}

// syntheticWBS08 builds a checksum-sound WBS08 container without copying a vendor image.
func syntheticWBS08(version, bootloader uint32) []byte {
	counts := []uint32{0x100, 0x40, 0x30, 0x20}
	versions := []uint32{version, bootloader, 0, 0}
	kinds := []uint16{1, 4, 13, 14}
	n := 0x84 + 4
	for _, size := range counts {
		n += int(size)
	}
	d := make([]byte, n)
	for i := range d {
		d[i] = byte(i*31 + 7)
	}
	put32(d, 0, uint32(n))
	put32(d, 4, 1)
	put32(d, 8, version)
	put32(d, 0x0C, 0x84)
	put32(d, 0x10, counts[0])
	binary.LittleEndian.PutUint16(d[0x2C:], 1)
	binary.LittleEndian.PutUint16(d[0x2E:], 80)
	offset := uint32(0x84)
	for i, kind := range kinds {
		at := 0x30 + 20*i
		binary.LittleEndian.PutUint16(d[at:], kind)
		binary.LittleEndian.PutUint16(d[at+2:], 16)
		put32(d, at+4, offset)
		put32(d, at+8, counts[i])
		put32(d, at+16, versions[i])
		offset += counts[i]
	}
	put32(d, 0x14, crc(d[0x84:0x84+int(counts[0])]))
	sealWBS08(d)
	return d
}

func sealWBS08Inner(d []byte) { put32(d, 0x80, crc(d[0x2C:0x80])) }

func sealWBS08(d []byte) {
	n := len(d)
	for i := range 4 {
		at := 0x30 + 20*i
		start, size := int(u32(d, at+4)), int(u32(d, at+8))
		if start >= 0 && start <= n-4 && size <= n-4-start {
			put32(d, at+12, crc(d[start:start+size]))
		}
	}
	put32(d, 0x28, crc(d[:0x28]))
	put32(d, 0x80, crc(d[0x2C:0x80]))
	put32(d, n-4, crc(d[:n-4]))
}

func TestInspectWBS08ReadsOnlyAnExactKnownStockContainer(t *testing.T) {
	if wbs08StockVersion != 3201 || wbs08StockSize != 1325892 ||
		wbs08StockSHA256 != "35eb494c028cb98df81d72a12e0df1f00890d1807287b41e36993829e4e1b784" {
		t.Fatal("WBS08 stock identity differs")
	}
	image := syntheticWBS08(3201, 12)
	h := digest(image)
	report, err := inspectWBS08(image, wbs08Stock{Version: 3201, Size: len(image), SHA256: h})
	want := Report{Model: "WBS08", Version: 3201, Size: len(image), SHA256: h, Bootloader: 12, Class: KnownStock}
	if err != nil || report != want {
		t.Fatalf("report %+v, error %v; want %+v", report, err, want)
	}
	for name, stock := range map[string]wbs08Stock{
		"size":    {Version: 3201, Size: len(image) + 1, SHA256: h},
		"hash":    {Version: 3201, Size: len(image), SHA256: digest([]byte("other"))},
		"version": {Version: 3200, Size: len(image), SHA256: h},
	} {
		t.Run("not stock by "+name, func(t *testing.T) {
			_, err := inspectWBS08(image, stock)
			wantWBS08Error(t, err, "not the known stock")
		})
	}
}

func TestInspectWBS08RefusesBrokenContainers(t *testing.T) {
	base := syntheticWBS08(3201, 12)
	stock := wbs08Stock{Version: 3201, Size: len(base), SHA256: digest(base)}
	clone := func() []byte { return slices.Clone(base) }
	change := func(want string, mutate func([]byte), seal bool) {
		t.Helper()
		t.Run(want, func(t *testing.T) {
			image := clone()
			mutate(image)
			if seal {
				sealWBS08(image)
			}
			_, err := inspectWBS08(image, stock)
			wantWBS08Error(t, err, want)
		})
	}
	t.Run("too short", func(t *testing.T) {
		_, err := inspectWBS08(make([]byte, minSize-1), stock)
		wantWBS08Error(t, err, "too short")
	})
	change("header", func(d []byte) { put32(d, 0, uint32(len(d)+1)) }, false)
	change("header", func(d []byte) { put32(d, 4, 2) }, false)
	change("header", func(d []byte) { put32(d, 8, 0) }, false)
	change("header", func(d []byte) { put32(d, 8, 0x1000000) }, false)
	change("preamble CRC", func(d []byte) { d[0x28] ^= 1 }, false)
	change("inner header", func(d []byte) { d[0x2C] = 0 }, false)
	change("inner header", func(d []byte) { d[0x2E] = 0 }, false)
	change("inner header CRC", func(d []byte) { d[0x80] ^= 1 }, false)
	change("section", func(d []byte) {
		binary.LittleEndian.PutUint16(d[0x30:], 2)
		sealWBS08Inner(d)
	}, false)
	change("section", func(d []byte) {
		binary.LittleEndian.PutUint16(d[0x32:], 15)
		sealWBS08Inner(d)
	}, false)
	change("section", func(d []byte) {
		put32(d, 0x34, 0x80)
		sealWBS08Inner(d)
	}, false)
	change("section", func(d []byte) {
		put32(d, 0x38, 0)
		sealWBS08Inner(d)
	}, false)
	change("section", func(d []byte) {
		put32(d, 0x30+60+8, uint32(len(d)))
		sealWBS08Inner(d)
	}, false)
	change("section", func(d []byte) { d[0x84] ^= 1 }, false)
	change("trailing", func(d []byte) { put32(d, 0x30+60+8, 0x1F) }, true)
	change("application record", func(d []byte) { put32(d, 0x08, 3200) }, true)
	change("application record", func(d []byte) { put32(d, 0x0C, 0x80) }, true)
	change("application record", func(d []byte) { put32(d, 0x10, 0) }, true)
	change("application record", func(d []byte) { put32(d, 0x14, 0) }, true)
	change("trailer CRC", func(d []byte) { d[len(d)-4] ^= 1 }, false)
}

func TestInspectSetReachesWBS08WithoutARecipe(t *testing.T) {
	image := syntheticWBS08(3201, 12)
	_, err := InspectSet(recipe.Set{}, image, "WBS08")
	wantWBS08Error(t, err, "not the known stock")
	_, err = InspectSet(recipe.Set{}, image, "WBS12")
	if !errors.Is(err, recipe.ErrUnknown) {
		t.Fatalf("WBS12 error %v, want %v", err, recipe.ErrUnknown)
	}
}

func FuzzInspectWBS08(f *testing.F) {
	valid := syntheticWBS08(3201, 12)
	f.Add(valid)
	f.Add([]byte{})
	bad := slices.Clone(valid)
	put32(bad, 0, 0)
	f.Add(bad)
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = inspectWBS08Stock(data)
		_, _ = InspectSet(recipe.Set{}, data, "WBS08")
		_, _ = inspectWBS08(data, wbs08Stock{Version: 3201, Size: len(data), SHA256: digest(data)})
	})
}
