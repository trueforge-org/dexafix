package bridgeproto

import (
	"encoding/json"
	"testing"
)

// The sleep mat is not a wire model: no scale command may name it.
func TestNoCommandAcceptsTheSleepMatAsAModel(t *testing.T) {
	sha := "d33481f3a0f6987c8e3f28182ccd5ecb87c6cea471e8ae21e6baf22716a413a3"
	for name, params := range map[string]map[string]any{
		CmdScanStart:        {"model": "WSM02"},
		CmdFirmwareGenerate: {"model": "WSM02"},
		CmdArtifactBegin:    {"model": "WSM02", "size": 1000, "sha256": sha, "filename": "f.bin"},
	} {
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateParameters(name, raw); err == nil {
			t.Errorf("%s accepts WSM02", name)
		}
	}
}
