// Package upstream holds what DexaFix copies unchanged from YourOwnWeigh (YOW): its licence, the
// time-zone test vectors, the bridge command contract, and the machine-readable map of the Go symbols that translate
// YOW code. The firmware recipes are copied to pkg/recipes. It imports the standard library only. UPSTREAM.md names the pinned commit
// and those files.
package upstream

import (
	_ "embed"
)

// Repository is the YOW repository and Commit the commit every copied or translated file was taken from.
// OpenThingsRepository is the OpenThings repository and OpenThingsCommit the commit its Sleep mat
// recipes (pkg/recipes/WSM02) were taken from; openthings/SOURCE.md lists them.
const (
	OpenThingsRepository = "https://github.com/nphil/openthings"
	OpenThingsCommit     = "8ddcf6dd6e77a27c38534e4b2f2e4b231ff84114"
)

//go:embed openthings/LICENSE
var openThingsLicense string

// OpenThingsLicense is OpenThings' MIT licence text, to be shown wherever its recipes are embedded.
func OpenThingsLicense() string { return openThingsLicense }

const (
	Repository = "https://github.com/tomanthony/YourOwnWeigh"
	Commit     = "ae2e533867b6bdecddf050fd435c175dee791e78"
)

//go:embed data/LICENSE
var license string

//go:embed data/contracts/time/v1/vectors.json
var timeVectors []byte

//go:embed data/contracts/bridge/v1/command.schema.json
var commandSchema []byte

//go:embed data/contracts/bridge/v1/commands.json
var commandList []byte

// CommandSchema is YOW's contracts/bridge/v1/command.schema.json, byte for byte. The slice is a copy.
func CommandSchema() []byte { return append([]byte(nil), commandSchema...) }

// Commands is YOW's contracts/bridge/v1/commands.json (the parameters of each bridge command), byte
// for byte. The slice is a copy.
func Commands() []byte { return append([]byte(nil), commandList...) }

// License is the MIT licence text of YOW (YOW:LICENSE), to be shown wherever its data is embedded.
func License() string { return license }

// TimeVectors is YOW's contracts/time/v1/vectors.json, byte for byte: a JSON array of
// {zone, utcSeconds, goff, dst, ngoff, wppHex}. The slice is a copy.
func TimeVectors() []byte { return append([]byte(nil), timeVectors...) }
