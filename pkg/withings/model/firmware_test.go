package devicemodel

import (
	"regexp"
	"strconv"
	"testing"

	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
)

func TestTheKnownFirmwareCanBeDownloadedAndTold(t *testing.T) {
	hash := regexp.MustCompile(`^[0-9a-f]{64}$`)
	seen := map[string]bool{}
	for _, f := range KnownFirmware() {
		key := f.Device + " " + strconv.Itoa(f.Version)
		for _, k := range []string{key, f.URL, f.SHA256} {
			if k != "" && seen[k] {
				t.Errorf("%s: %q twice", key, k)
			}
			seen[k] = true
		}
		if f.Device == "" || f.Label == "" || f.Version <= 0 {
			t.Errorf("%s: incomplete %+v", key, f)
		}
		if _, err := bridgeapi.ParseFirmwareURL(f.URL, "https", "http"); err != nil {
			t.Errorf("%s: %v", key, err)
		}
		if (f.SHA256 == "") != (f.Size == 0) || (f.SHA256 != "" && !hash.MatchString(f.SHA256)) || f.Size > bridgeapi.MaxFirmwareBytes {
			t.Errorf("%s: size %d, hash %q", key, f.Size, f.SHA256)
		}
	}
}
