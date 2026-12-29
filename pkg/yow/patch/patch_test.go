package patch_test

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"slices"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

var le = binary.LittleEndian

// The three container families, each by one model.
var families = []string{"WBS06", "WBS13", "WBS05S"}

func set(b []byte, at int, v uint32) { le.PutUint32(b[at:], v) }

func get(b []byte, at int) int { return int(le.Uint32(b[at:])) }

// reseal recomputes every checksum of an image, those of the other sections too, so that a test
// reaches the check behind them. Ranges that do not fit are left alone.
func reseal(model string, d []byte) []byte {
	sum := func(at, from, to int) {
		if from >= 0 && from <= to && to <= len(d) && at+4 <= len(d) {
			set(d, at, crc32.ChecksumIEEE(d[from:to]))
		}
	}
	if len(d) < 0x100 {
		return d
	}
	switch model {
	case "WBS13":
		for i := range 4 {
			at := 4 + 20*i
			sum(at+12, get(d, at+4), get(d, at+4)+get(d, at+8))
		}
		sum(84, 0, 84)
	case "WBS05S":
		for _, at := range []int{4, 24, 44, 64} {
			sum(at+12, get(d, at+4), get(d, at+4)+get(d, at+8))
		}
		sum(0x64, 0, 0x64)
	default:
		for i := range 4 {
			end := len(d) - 4
			if i < 3 {
				end = get(d, 0x30+20*(i+1)+4)
			}
			sum(0x30+20*i+12, get(d, 0x30+20*i+4), end)
		}
		set(d, 0x14, uint32(get(d, 0x3C)))
		sum(0x28, 0, 0x28)
		sum(0x80, 0x2C, 0x80)
		sum(len(d)-4, 0, len(d)-4)
	}
	return d
}

func wantError(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Errorf("error %v, want %q", err, part)
	}
}

func TestEveryFamilyIsInspectedAndPatched(t *testing.T) {
	for _, model := range []string{"WS30", "WS50", "WBS04", "WBS05", "WBS06", "WBS13", "WBS05S"} {
		im := imagesim.New(model)
		c := patch.NewChecker(im.Recipe)
		out, err := c.Apply(im.Stock)
		if err != nil || !bytes.Equal(out, im.Release) {
			t.Fatalf("%s: %v", model, err)
		}
		if again, err := patch.Apply(im.Stock, im.Recipe); err != nil || !bytes.Equal(again, out) {
			t.Fatalf("%s: %v", model, err)
		}
		changed := slices.Clone(im.Stock)
		changed[appStart(model)+200]++
		for _, tc := range []struct {
			image   []byte
			class   patch.Class
			version uint32
			status  string
		}{
			{im.Stock, patch.KnownStock, imagesim.StockVersion, ""},
			{out, patch.KnownRelease, imagesim.ReleaseVersion, "released"},
			{reseal(model, changed), patch.Custom, imagesim.StockVersion, ""},
		} {
			r, err := c.Inspect(tc.image)
			want := patch.Report{Model: model, Version: tc.version, Size: len(tc.image), SHA256: imagesim.Hash(tc.image),
				Bootloader: imagesim.Bootloader, Class: tc.class, ReleaseStatus: tc.status}
			if err != nil || r != want {
				t.Errorf("%s: %+v %v", model, r, err)
			}
		}
	}
}

func appStart(model string) int {
	switch model {
	case "WBS13":
		return 88
	case "WBS05S":
		return 0x68
	}
	return 0x84
}

func TestAReleaseKeepsTheStatusOfItsRecipe(t *testing.T) {
	im := imagesim.New("WBS05")
	im.Recipe.ReleaseStatus = "candidate"
	if r, err := patch.NewChecker(im.Recipe).Inspect(im.Release); err != nil || r.ReleaseStatus != "candidate" {
		t.Fatal(r, err)
	}
}

type breakage struct {
	name string
	// stale leaves the checksums as they are.
	stale  bool
	mutate func([]byte) []byte
	recipe func(*recipe.Recipe)
	want   string
}

func at(offset int, v uint32) func([]byte) []byte {
	return func(d []byte) []byte { set(d, offset, v); return d }
}

func flip(offset int) func([]byte) []byte {
	return func(d []byte) []byte { d[offset] ^= 1; return d }
}

func legacyBreakages(im imagesim.Image) []breakage {
	n := len(im.Stock)
	// The starts of the second and fourth section, and the end of the application.
	second, fourth, appEnd := get(im.Stock, 0x48), get(im.Stock, 0x70), 0x84+imagesim.AppSize
	return []breakage{
		{name: "length word", mutate: at(0, 5), want: "container header"},
		{name: "magic", mutate: at(4, 2), want: "container header"},
		{name: "marker", mutate: at(0x2C, 1), want: "container header"},
		{name: "header crc", stale: true, mutate: flip(0x28), want: "CRC mismatch"},
		{name: "table crc", stale: true, mutate: flip(0x80), want: "CRC mismatch"},
		{name: "file crc", stale: true, mutate: flip(n - 1), want: "CRC mismatch"},
		{name: "version zero", mutate: at(8, 0), want: "firmware version"},
		{name: "version too high", mutate: at(8, 0x1000000), want: "firmware version"},
		{name: "section kind", mutate: at(0x30, 9), want: "Section 1"},
		{name: "section start too low", mutate: at(0x34, 0x80), want: "Section 1"},
		{name: "empty section", mutate: at(0x38, 0), want: "Section 1"},
		{name: "section overlaps the next", mutate: at(0x38, imagesim.AppSize+1), want: "Section 1"},
		{name: "next section past the end", mutate: at(0x48, uint32(n)), want: "Section 1"},
		{name: "section crc", stale: true, mutate: func(d []byte) []byte {
			d[second]++
			set(d, n-4, crc32.ChecksumIEEE(d[:n-4]))
			return d
		}, want: "Section 2"},
		{name: "fewer resources in the recipe", recipe: func(r *recipe.Recipe) { r.Resources = r.Resources[:2] }, want: "baseline"},
		{name: "resource size", recipe: func(r *recipe.Recipe) { r.Resources[0].Size++ }, want: "baseline"},
		{name: "resource version", recipe: func(r *recipe.Recipe) { r.Resources[1].Version++ }, want: "baseline"},
		{name: "resource bytes", mutate: flip(second), want: "baseline"},
		{name: "application start", mutate: func(d []byte) []byte { set(d, 0x34, 0x88); set(d, 0x38, imagesim.AppSize-4); return d }, want: "identity"},
		{name: "application detail", mutate: at(0x40, 5), want: "identity"},
		{name: "tail version", mutate: at(appEnd-4, 5), want: "identity"},
		{name: "stack pointer", mutate: at(0x84, 5), want: "identity"},
		{name: "flash limit", recipe: func(r *recipe.Recipe) { r.FlashLimit = 0x4000 }, want: "reset vector"},
		{name: "reset below", mutate: at(0x88, 0x3001), want: "reset vector"},
		{name: "reset above", mutate: at(0x88, 0x4101), want: "reset vector"},
		{name: "reset not thumb", mutate: at(0x88, 0x4000), want: "reset vector"},
		{name: "runtime version", mutate: at(0x84+imagesim.RuntimeAt, 5), want: "Runtime"},
		{name: "runtime version of the recipe", recipe: func(r *recipe.Recipe) { v := uint32(5); r.RuntimeVersion = &v }, want: "Runtime"},
		{name: "runtime word outside", recipe: func(r *recipe.Recipe) { r.ExpansionAt = n + 4 }, want: "Runtime"},
		{name: "runtime word before the image", recipe: func(r *recipe.Recipe) { r.ExpansionAt = 0 }, want: "Runtime"},
		{name: "bootloader", mutate: at(fourth+60, 9), want: "baseline"},
		{name: "bootloader of the recipe", recipe: func(r *recipe.Recipe) { r.Bootloader++ }, want: "bootloader version"},
		{name: "radio mirror 1", mutate: at(0x18, 1), want: "radio offsets"},
		{name: "radio mirror 2", mutate: at(0x1C, 1), want: "radio offsets"},
		{name: "radio mirror 3", mutate: at(0x20, 1), want: "radio offsets"},
		{name: "radio mirror 4", mutate: at(0x24, 1), want: "radio offsets"},
		{name: "size mirror", mutate: at(0x10, 1), want: "size/CRC"},
		{name: "crc mirror", stale: true, mutate: func(d []byte) []byte {
			set(d, 0x14, 1)
			set(d, 0x28, crc32.ChecksumIEEE(d[:0x28]))
			set(d, n-4, crc32.ChecksumIEEE(d[:n-4]))
			return d
		}, want: "size/CRC"},
	}
}

func wbs13Breakages(im imagesim.Image) []breakage {
	second := get(im.Stock, 28)
	return []breakage{
		{name: "type", mutate: at(0, 0x500002), want: "container header"},
		{name: "length", mutate: flip(2), want: "container header"},
		{name: "header crc", stale: true, mutate: flip(84), want: "header CRC"},
		{name: "record kind", mutate: flip(4), want: "layout"},
		{name: "record length", mutate: flip(6), want: "layout"},
		{name: "record start", mutate: at(8, 92), want: "layout"},
		{name: "empty record", mutate: at(12, 0), want: "layout"},
		{name: "unaligned record", mutate: at(12, imagesim.AppSize+2), want: "layout"},
		{name: "record past the end", mutate: at(12, 1<<30), want: "layout"},
		{name: "record crc", stale: true, mutate: func(d []byte) []byte {
			d[second]++
			return d
		}, want: "layout"},
		{name: "fewer resources in the recipe", recipe: func(r *recipe.Recipe) { r.Resources = r.Resources[:2] }, want: "baseline"},
		{name: "resource type", recipe: func(r *recipe.Recipe) { r.Resources[0].Type++ }, want: "baseline"},
		{name: "resource size", recipe: func(r *recipe.Recipe) { r.Resources[0].Size++ }, want: "baseline"},
		{name: "resource version", recipe: func(r *recipe.Recipe) { r.Resources[0].Version++ }, want: "baseline"},
		{name: "resource bytes", mutate: flip(second), want: "baseline"},
		{name: "trailing bytes", mutate: func(d []byte) []byte { return append(d, 0, 0, 0, 0) }, want: "trailing"},
		{name: "version zero", mutate: at(20, 0), want: "identity"},
		{name: "version too high", mutate: at(20, 0x1000000), want: "identity"},
		{name: "stack pointer", mutate: at(88, 5), want: "identity"},
		{name: "reset not thumb", mutate: at(92, 0x08008040), want: "identity"},
		{name: "reset below", mutate: at(92, 0x08007001), want: "identity"},
		{name: "reset above", mutate: at(92, 0x08008101), want: "identity"},
		{name: "application too big", recipe: func(r *recipe.Recipe) { r.ApplicationMaxSize = imagesim.AppSize - 1 }, want: "identity"},
		{name: "runtime word before the application", recipe: func(r *recipe.Recipe) { r.RuntimeVersionOffset = 0 }, want: "identity"},
		{name: "runtime word after the application", recipe: func(r *recipe.Recipe) { r.RuntimeVersionOffset = 88 + imagesim.AppSize }, want: "identity"},
		{name: "runtime version", mutate: at(88+imagesim.RuntimeAt, 5), want: "identity"},
		{name: "tail version", mutate: at(88+imagesim.AppSize-4, 5), want: "identity"},
	}
}

func wbs05sBreakages(im imagesim.Image) []breakage {
	bt := get(im.Stock, 68)
	return []breakage{
		{name: "marker", mutate: at(0, 5), want: "container header"},
		{name: "header crc", stale: true, mutate: flip(0x64), want: "header CRC"},
		{name: "unknown tag", mutate: at(24, 0x100009), want: "tag"},
		{name: "duplicate record", mutate: func(d []byte) []byte { copy(d[64:84], d[4:24]); return d }, want: "Duplicate"},
		{name: "section start too low", mutate: at(8, 0x64), want: "app section"},
		{name: "empty section", mutate: at(12, 0), want: "app section"},
		{name: "section past the end", mutate: at(12, 1<<30), want: "app section"},
		{name: "section crc", stale: true, mutate: func(d []byte) []byte { d[bt]++; return d }, want: "bt section"},
		{name: "a section missing", mutate: func(d []byte) []byte {
			copy(d[64:80], []byte{0x0A, 0, 0x0C, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
			set(d, 68, uint32(len(d)-64))
			copy(d[80:100], make([]byte, 20))
			set(d, 80, 0x000C000A)
			set(d, 84, uint32(len(d)-64))
			set(d, 96, 0x000C000A)
			return d
		}, want: "missing sections"},
		{name: "application start", mutate: func(d []byte) []byte { set(d, 8, 0x6C); set(d, 12, imagesim.AppSize-4); return d }, want: "identity"},
		{name: "crc mirror", stale: true, mutate: func(d []byte) []byte { return reseal05sHeader(markerFirst(d)) }, want: "identity"},
		{name: "stack pointer", mutate: at(0x68, 5), want: "identity"},
		{name: "reset not thumb", mutate: at(0x6C, 0x4000), want: "identity"},
		{name: "tail version", mutate: at(0x68+imagesim.AppSize-4, 5), want: "identity"},
		{name: "version zero", mutate: func(d []byte) []byte { set(d, 20, 0); set(d, 0x68+imagesim.AppSize-4, 0); return d }, want: "identity"},
		{name: "version too high", mutate: func(d []byte) []byte {
			set(d, 20, 0x1000000)
			set(d, 0x68+imagesim.AppSize-4, 0x1000000)
			return d
		}, want: "identity"},
		{name: "end marker elsewhere", mutate: at(88, 5), want: "end/hash"},
		{name: "no room for the hash", mutate: func(d []byte) []byte { return d[:len(d)-1] }, want: "end/hash"},
		{name: "resource count", recipe: func(r *recipe.Recipe) { r.Resources = r.Resources[:2] }, want: "resource count"},
		{name: "resource type", recipe: func(r *recipe.Recipe) { r.Resources[0].Type++ }, want: "baseline"},
		{name: "resource size", recipe: func(r *recipe.Recipe) { r.Resources[0].Size++ }, want: "baseline"},
		{name: "resource version", recipe: func(r *recipe.Recipe) { r.Resources[0].Version++ }, want: "baseline"},
		{name: "resource bytes", mutate: flip(bt), want: "baseline"},
	}
}

func TestDamagedImagesAreRefused(t *testing.T) {
	for model, list := range map[string]func(imagesim.Image) []breakage{
		"WBS06": legacyBreakages, "WBS13": wbs13Breakages, "WBS05S": wbs05sBreakages,
	} {
		for _, b := range list(imagesim.New(model)) {
			t.Run(model+" "+b.name, func(t *testing.T) {
				im := imagesim.New(model)
				d := slices.Clone(im.Stock)
				if b.mutate != nil {
					d = b.mutate(d)
				}
				if !b.stale {
					d = reseal(model, d)
				}
				if b.recipe != nil {
					b.recipe(&im.Recipe)
				}
				_, err := patch.NewChecker(im.Recipe).Inspect(d)
				wantError(t, err, b.want)
			})
		}
	}
}

func TestSizeBlockedImagesAndUnknownModelsAreRefused(t *testing.T) {
	im := imagesim.New("WBS06")
	c := patch.NewChecker(im.Recipe)
	_, err := c.Inspect(im.Stock[:0xFF])
	wantError(t, err, "size outside")
	small := c
	small.Recipe.MaxSize = len(im.Stock) - 1
	_, err = small.Inspect(im.Stock)
	wantError(t, err, "size outside")
	c.Blocked[imagesim.Hash(im.Stock)] = true
	_, err = c.Inspect(im.Stock)
	wantError(t, err, "defective")
	// Each checker has its own list.
	if _, err := patch.NewChecker(im.Recipe).Inspect(im.Stock); err != nil {
		t.Fatal(err)
	}
	im.Recipe.Model = "WBS99"
	_, err = patch.NewChecker(im.Recipe).Inspect(im.Stock)
	wantError(t, err, "Unsupported")
}

func TestTheModelFunctionsUseTheEmbeddedRecipes(t *testing.T) {
	for _, model := range []string{"WS30", "WBS03"} {
		_, err := patch.Inspect(imagesim.New(model).Stock, model)
		wantError(t, err, "baseline")
	}
	_, err := patch.Inspect(nil, "WBS99")
	wantError(t, err, "Unsupported")
	blockedLen := 0
	for h := range patch.NewChecker(recipe.Recipe{}).Blocked {
		blockedLen += len(h)
	}
	if blockedLen != 5*64 {
		t.Errorf("blocked hashes: %d characters", blockedLen)
	}
	if n := len(patch.NewChecker(recipe.Recipe{Model: "WBS06"}).Stock); n != 1 {
		t.Errorf("stock profiles: %d", n)
	}
}

func TestAnOlderStockImageIsInspectedButNeverPatched(t *testing.T) {
	im := imagesim.New("WBS06")
	// An older stock image: its own version and runtime word, and another Bluetooth payload.
	old := slices.Clone(im.Stock)
	bt := get(old, 0x5C)
	old[bt] ^= 1
	set(old, 8, 551)
	set(old, 0x40, 551)
	set(old, 0x84+imagesim.AppSize-4, 551)
	set(old, 0x84+200, 551)
	old = reseal("WBS06", old)
	profile := patch.StockProfile{Version: 551, RuntimeVersionOffset: 0x84 + 200,
		Resources: map[int]recipe.Resource{1: {Size: 16, SHA256: imagesim.Hash(old[bt : bt+16])}}}
	c := patch.NewChecker(im.Recipe)
	_, err := c.Inspect(old)
	wantError(t, err, "baseline")
	c.Stock = map[string]patch.StockProfile{imagesim.Hash(old): profile}
	r, err := c.Inspect(old)
	if err != nil || r.Class != patch.KnownStock || r.Version != 551 {
		t.Fatal(r, err)
	}
	_, err = c.Apply(old)
	wantError(t, err, "hash/length")
	// The profile's version is what the header must say.
	profile.Version = 552
	set(old, 0x84+200, 552)
	old = reseal("WBS06", old)
	c.Stock = map[string]patch.StockProfile{imagesim.Hash(old): profile}
	_, err = c.Inspect(old)
	wantError(t, err, "Runtime")
}

func TestApplyRefuses(t *testing.T) {
	for _, tc := range []struct {
		name   string
		model  string
		change func(*patch.Checker, *imagesim.Image)
		want   string
	}{
		{"another size", "WBS06", func(c *patch.Checker, _ *imagesim.Image) { c.Recipe.SourceSize++ }, "hash/length"},
		{"another stock image", "WBS06", func(_ *patch.Checker, im *imagesim.Image) { im.Stock[200]++ }, "hash/length"},
		{"a stock image that fails inspection", "WBS06", func(c *patch.Checker, im *imagesim.Image) { c.Blocked[imagesim.Hash(im.Stock)] = true }, "defective"},
		{"an expansion size that is not allowed", "WBS06", func(c *patch.Checker, _ *imagesim.Image) { c.Recipe.ExpansionSize = 16384 }, "Invalid expansion"},
		{"an expansion size WBS13 does not allow", "WBS13", func(c *patch.Checker, _ *imagesim.Image) { c.Recipe.ExpansionSize = 100 }, "Invalid expansion"},
		{"an expansion at the end", "WBS06", func(c *patch.Checker, im *imagesim.Image) {
			// The word there is the bootloader's version.
			v := uint32(imagesim.Bootloader)
			c.Recipe.RuntimeVersion, c.Recipe.ExpansionAt = &v, len(im.Stock)-4
		}, "Invalid expansion"},
		{"an expansion in the header", "WBS13", func(c *patch.Checker, _ *imagesim.Image) { c.Recipe.ExpansionAt = 0x58 }, "Invalid expansion"},
		{"a copy before the expansion", "WBS06", func(c *patch.Checker, _ *imagesim.Image) { c.Recipe.SourceCopies[0].Offset-- }, "Copy"},
		{"a copy past the expansion", "WBS06", func(c *patch.Checker, _ *imagesim.Image) { c.Recipe.SourceCopies[0].Length = 4097 }, "Copy"},
		{"an empty copy", "WBS06", func(c *patch.Checker, _ *imagesim.Image) { c.Recipe.SourceCopies[0].Length = 0 }, "Copy"},
		{"a copy from before the image", "WBS06", func(c *patch.Checker, _ *imagesim.Image) { c.Recipe.SourceCopies[0].SourceOffset = -1 }, "Copy"},
		{"a copy from past the image", "WBS06", func(c *patch.Checker, im *imagesim.Image) { c.Recipe.SourceCopies[0].SourceOffset = len(im.Stock) - 1 }, "Copy"},
		{"a write that is not hex", "WBS06", func(c *patch.Checker, _ *imagesim.Image) { c.Recipe.Writes[0].Hex = "zz" }, "replacement"},
		{"writes out of order", "WBS06", func(c *patch.Checker, _ *imagesim.Image) {
			c.Recipe.Writes = append(c.Recipe.Writes, c.Recipe.Writes[0])
		}, "replacement"},
		{"a write past the image", "WBS06", func(c *patch.Checker, _ *imagesim.Image) { c.Recipe.Writes[0].Offset = 1 << 40 }, "replacement"},
		{"a write of another length", "WBS06", func(c *patch.Checker, _ *imagesim.Image) { c.Recipe.Writes[0].Length++ }, "replacement"},
		{"a write over other bytes", "WBS06", func(c *patch.Checker, _ *imagesim.Image) { c.Recipe.Writes[0].BeforeSHA256 = imagesim.Hash(nil) }, "preimage"},
		{"another output size", "WBS06", func(c *patch.Checker, _ *imagesim.Image) { c.Recipe.OutputSize++ }, "differs from tested release"},
		{"another output", "WBS06", func(c *patch.Checker, _ *imagesim.Image) { c.Recipe.OutputSHA256 = imagesim.Hash(nil) }, "differs from tested release"},
		{"an output that fails inspection", "WBS06", func(c *patch.Checker, im *imagesim.Image) { c.Blocked[imagesim.Hash(im.Release)] = true }, "defective"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			im := imagesim.New(tc.model)
			c := patch.NewChecker(im.Recipe)
			tc.change(&c, &im)
			out, err := c.Apply(im.Stock)
			wantError(t, err, tc.want)
			if out != nil {
				t.Error("an image was returned")
			}
		})
	}
}

func reseal05sHeader(d []byte) []byte {
	set(d, 0x64, crc32.ChecksumIEEE(d[:0x64]))
	return d
}

// markerFirst moves the end marker of a WBS05S image before the section records, which leaves the
// word at 0x10 in it, free of the application record's checksum.
func markerFirst(d []byte) []byte {
	records := slices.Clone(d[4:84])
	clear(d[4:100])
	set(d, 4, 0x000C000A)
	set(d, 8, uint32(len(d)-64))
	copy(d[20:], records)
	return d
}
