// Package upstream holds what DexaFix copies unchanged from YourOwnWeigh (YOW): its licence, the
// time-zone test vectors, and the machine-readable map of the Go symbols that mirror YOW code. It
// imports the standard library only. UPSTREAM.md names the pinned commit and the mirrored files.
package upstream

import (
	_ "embed"
)

// Repository is the YOW repository and Commit the commit every mirrored file was taken from.
const (
	Repository = "https://github.com/tomanthony/YourOwnWeigh"
	Commit     = "d5dcefd41ac1fcf63e9e7e0b050c78b488f330a5"
)

//go:embed data/LICENSE
var license string

//go:embed data/contracts/time/v1/vectors.json
var timeVectors []byte

// License is the MIT licence text of YOW (YOW:LICENSE), to be shown wherever its data is embedded.
func License() string { return license }

// TimeVectors is YOW's contracts/time/v1/vectors.json, byte for byte: a JSON array of
// {zone, utcSeconds, goff, dst, ngoff, wppHex}. The slice is a copy.
func TimeVectors() []byte { return append([]byte(nil), timeVectors...) }
