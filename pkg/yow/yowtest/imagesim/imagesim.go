// Package imagesim builds small synthetic firmware images in the three container layouts, with a
// recipe that turns the stock one into the release one. No byte of them is a vendor's. It is test
// support and, like the other simulators, independent of the code under test (pkg/yow/patch).
package imagesim

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"hash/crc32"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing/fstest"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
)

// What the synthetic images hold.
const (
	StockVersion   = 1000
	ReleaseVersion = 100
	Bootloader     = 7
	StackPointer   = 0x20030000
	// AppSize is the size of the stock application; RuntimeAt is where in it the running code's
	// version word is, and the expansion follows that word.
	AppSize   = 256
	RuntimeAt = 124
)

// Image is a stock image, its release and the recipe between them.
type Image struct {
	Stock, Release []byte
	Recipe         recipe.Recipe
}

type part struct {
	kind, version uint32
	data          []byte
}

// Hash is the SHA-256 of b in hex.
func Hash(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

var le = binary.LittleEndian

// New builds the images of a model, by our name or YOW's key, or of the sleep mat.
func New(model string) Image { return NewVersions(model, StockVersion, ReleaseVersion) }

// NewSleep builds the images of the sleep mat with a release of this version, all from one stock image
// as the pinned builds of a mat are.
func NewSleep(version uint32) Image { return NewVersions("WSM02", StockVersion, version) }

// NewVersions is New with a stock and a release version of its own. Images with the same stock version
// share the stock image.
func NewVersions(model string, stockVersion, releaseVersion uint32) Image {
	p, _ := yowprofile.Lookup(model)
	bootloader, stack, expansion := uint32(Bootloader), uint32(StackPointer), 4096
	sleep, isSleep := yowprofile.SleepLookup(model)
	if isSleep {
		p.YOWKey = sleep.Name
		bootloader, stack, expansion = uint32(sleep.Bootloader), sleep.StackPointer, sleep.ExpansionSize
	}
	bl := bytes.Repeat([]byte{4}, 64)
	le.PutUint32(bl[60:], bootloader)
	wifi, bt := bytes.Repeat([]byte{12}, 32), bytes.Repeat([]byte{13}, 16)
	var parts []part
	var container func([]byte, uint32, []part) []byte
	appStart, reset := 0x84, uint32(0x4001)
	switch p.YOWKey {
	case "WBS13":
		parts = []part{{4, 2, bl}, {12, 3, wifi}, {13, 0, bt}}
		container, appStart, expansion, reset = tlv, 88, 8192, 0x08008041
	case "WBS05S":
		parts = []part{{0x100004, 8, bl}, {0x10000D, 0, wifi}, {0x10000E, 0, bt}}
		container, appStart = tagged, 0x68
	default:
		parts = []part{{0x100002, 0, wifi}, {0x100003, 0, bt}, {0x100004, bootloader, bl}}
		container = legacy
	}
	app := make([]byte, AppSize)
	for i := range app {
		app[i] = byte(i)
	}
	le.PutUint32(app, stack)
	le.PutUint32(app[4:], reset)
	le.PutUint32(app[RuntimeAt:], stockVersion)
	le.PutUint32(app[AppSize-4:], stockVersion)
	stock := container(app, stockVersion, parts)

	// The release: the application grown after the runtime word, with a copy of its first words and
	// the new version in both places.
	at := appStart + RuntimeAt + 4
	grown := slices.Concat(app[:RuntimeAt+4], make([]byte, expansion), app[RuntimeAt+4:])
	cp := recipe.Copy{SourceOffset: appStart, Offset: at, Length: 16}
	copy(grown[RuntimeAt+4:], stock[cp.SourceOffset:cp.SourceOffset+cp.Length])
	le.PutUint32(grown[RuntimeAt:], releaseVersion)
	le.PutUint32(grown[len(grown)-4:], releaseVersion)
	release := container(grown, releaseVersion, parts)

	base := slices.Concat(stock[:at], make([]byte, expansion), stock[at:])
	copy(base[cp.Offset:], stock[cp.SourceOffset:cp.SourceOffset+cp.Length])
	r := recipe.Recipe{
		Format: recipe.FormatYOW, Model: p.YOWKey, Version: releaseVersion, StockVersion: stockVersion, Bootloader: bootloader,
		ID: "yow" + strconv.Itoa(int(releaseVersion)), Label: "YOW release " + strconv.Itoa(int(releaseVersion)),
		SourceSize: len(stock), OutputSize: len(release), SourceSHA256: Hash(stock), OutputSHA256: Hash(release),
		MaxSize: 1 << 20, StackPointer: stack, ExpansionAt: at, ExpansionSize: expansion,
		SourceCopies: []recipe.Copy{cp}, Writes: Diff(base, release),
	}
	if p.YOWKey == "WBS13" {
		r.Container, r.RuntimeVersionOffset, r.ApplicationMaxSize = "wbs13-tlv", appStart+RuntimeAt, 1<<16
	}
	if isSleep {
		r.MaxSize, r.FlashLimit, r.HostLimit = sleep.MaxSize, sleep.FlashLimit, sleep.HostnameLimit
		r.ID, r.Label = "ot"+strconv.Itoa(int(releaseVersion)), "OpenThings build "+strconv.Itoa(int(releaseVersion))
	}
	for i, q := range parts {
		r.Resources = append(r.Resources, recipe.Resource{Index: i + 1, Type: q.kind, Size: len(q.data), Version: q.version, SHA256: Hash(q.data)})
	}
	return Image{Stock: stock, Release: release, Recipe: r}
}

// File is where the recipe of an image lies in a tree of recipes, and what is in the file.
func (i Image) File() (string, []byte) {
	r := i.Recipe
	if r.Format == recipe.FormatYOW {
		r.ID, r.Label, r.Description = "", "", "" // YOW's files have none
	}
	b, _ := json.Marshal(r) // strings and numbers
	return i.path(i.Recipe.ID), b
}

// Derived is where a derived recipe based on the image's stock version lies, and what is in the file.
func (i Image) Derived(r recipe.Recipe) (string, []byte) {
	b, _ := json.Marshal(r) // strings and numbers
	return i.path(r.ID), b
}

func (i Image) path(id string) string {
	return path.Join(i.Recipe.Model, strconv.Itoa(int(i.Recipe.StockVersion)), id+".json")
}

// Pin is the pin that makes the image's recipe the default of its model.
func (i Image) Pin() yowprofile.Firmware {
	name := i.Recipe.Model
	if p, ok := yowprofile.Lookup(name); ok {
		name = p.Name
	}
	return yowprofile.Firmware{Model: name,
		Stock:   yowprofile.Image{Version: int(i.Recipe.StockVersion), Size: len(i.Stock), SHA256: Hash(i.Stock)},
		Patched: yowprofile.Image{Version: int(i.Recipe.Version), Size: len(i.Release), SHA256: Hash(i.Release)}}
}

// Tree is the recipe files of the images, as pkg/recipes has them.
func Tree(images ...Image) fstest.MapFS {
	out := fstest.MapFS{}
	for _, i := range images {
		name, data := i.File()
		out[name] = &fstest.MapFile{Data: data}
	}
	return out
}

// Diff is the writes that turn from into to; both have the same length.
func Diff(from, to []byte) []recipe.Write {
	var out []recipe.Write
	for i := 0; i < len(from); i++ {
		if from[i] == to[i] {
			continue
		}
		start := i
		for i < len(from) && from[i] != to[i] {
			i++
		}
		out = append(out, recipe.Write{Offset: start, Length: i - start,
			Hex: strings.ToLower(hex.EncodeToString(to[start:i])), BeforeSHA256: Hash(from[start:i])})
	}
	return out
}

func words(b []byte, at int, v ...uint32) {
	for i, x := range v {
		le.PutUint32(b[at+4*i:], x)
	}
}

// legacy is the four-section container.
func legacy(app []byte, version uint32, parts []part) []byte {
	all := append([]part{{0x100001, version, app}}, parts...)
	d := make([]byte, 0x84)
	starts := make([]uint32, len(all))
	for i, p := range all {
		starts[i] = uint32(len(d))
		d = append(d, p.data...)
		words(d, 0x30+20*i, p.kind, starts[i], uint32(len(p.data)), crc32.ChecksumIEEE(p.data), p.version)
	}
	d = append(d, 0, 0, 0, 0)
	words(d, 0, uint32(len(d)), 1, version)
	words(d, 0x10, uint32(len(app)), crc32.ChecksumIEEE(app))
	words(d, 0x18, starts[1], uint32(len(all[1].data)), starts[2], uint32(len(all[2].data)))
	words(d, 0x28, crc32.ChecksumIEEE(d[:0x28]), 0x500001)
	words(d, 0x80, crc32.ChecksumIEEE(d[0x2C:0x80]))
	words(d, len(d)-4, crc32.ChecksumIEEE(d[:len(d)-4]))
	return d
}

// tlv is WBS13's container.
func tlv(app []byte, version uint32, parts []part) []byte {
	all := append([]part{{1, version, app}}, parts...)
	d := make([]byte, 88)
	le.PutUint16(d, 1)
	le.PutUint16(d[2:], 80)
	for i, p := range all {
		at := 4 + 20*i
		le.PutUint16(d[at:], uint16(p.kind))
		le.PutUint16(d[at+2:], 16)
		words(d, at+4, uint32(len(d)), uint32(len(p.data)), crc32.ChecksumIEEE(p.data), p.version)
		d = append(d, p.data...)
	}
	words(d, 84, crc32.ChecksumIEEE(d[:84]))
	return d
}

// tagged is WBS05S's container.
func tagged(app []byte, version uint32, parts []part) []byte {
	all := append([]part{{0x100001, version, app}}, parts...)
	d := make([]byte, 0x68)
	words(d, 0, 0x00600001)
	for i, p := range all {
		words(d, 4+20*i, p.kind, uint32(len(d)), uint32(len(p.data)), crc32.ChecksumIEEE(p.data), p.version)
		d = append(d, p.data...)
	}
	words(d, 84, 0x000C000A, uint32(len(d)))
	words(d, 0x64, crc32.ChecksumIEEE(d[:0x64]))
	return append(d, bytes.Repeat([]byte{0xEE}, 64)...)
}
