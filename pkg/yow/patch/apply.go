package patch

import (
	"encoding/hex"
	"errors"
	"slices"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// Apply builds the recipe's release from its stock image. It accepts that image only, and gives the
// recipe's output only.
//
// yow:mirror bridge/src/yow_bridge/firmware/__init__.py#apply
func (c Checker) Apply(source []byte) ([]byte, error) {
	p := c.Recipe
	if len(source) != p.SourceSize || digest(source) != p.SourceSHA256 {
		return nil, errors.New("Stock image hash/length mismatch")
	}
	if _, err := c.Inspect(source); err != nil {
		return nil, err
	}
	at, n := p.ExpansionAt, p.ExpansionSize
	allowed, minimum := []int{4096, 8192}, 0x84
	if p.Model == "WBS13" {
		allowed, minimum = []int{0, 4096, 8192, 16384}, 0x58
	}
	if p.Model == "WBS08" { // an in-place patch, or an expansion at the end of the application
		allowed, minimum = []int{0, 4096}, 0x80
	}
	if sp, ok := yowprofile.SleepLookup(p.Model); ok {
		allowed = []int{sp.ExpansionSize}
	}
	if at <= minimum || at >= len(source)-4 || !slices.Contains(allowed, n) {
		return nil, errors.New("Invalid expansion")
	}
	out := slices.Concat(source[:at], make([]byte, n), source[at:])
	for _, cp := range p.SourceCopies {
		a, b, size := cp.Offset, cp.SourceOffset, cp.Length
		// The differences, not the sums, so that nothing can overflow.
		if size <= 0 || a < at || a > at+n || size > at+n-a || b < 0 || b > len(source) || size > len(source)-b {
			return nil, errors.New("Copy outside bounds")
		}
		copy(out[a:a+size], source[b:b+size])
	}
	end := 0
	for _, w := range p.Writes {
		value, err := hex.DecodeString(w.Hex)
		start, length := w.Offset, w.Length
		if err != nil || start < end || length <= 0 || start > len(out) || length > len(out)-start ||
			len(value) != length || digest(out[start:start+length]) != w.BeforeSHA256 {
			return nil, errors.New("Invalid replacement bounds/preimage")
		}
		copy(out[start:], value)
		end = start + length
	}
	if len(out) != p.OutputSize || digest(out) != p.OutputSHA256 {
		return nil, errors.New("Generated image differs from tested release")
	}
	if _, err := c.Inspect(out); err != nil {
		return nil, err
	}
	return out, nil
}
