package main

import (
	"fmt"
	"strings"
)

// dumpProfile describes the identity fields that select a recognized dump
// profile. FactoryState is checked only when RequireFactoryState is set;
// otherwise it is device state that is reported but never blocks a dump.
type dumpProfile struct {
	Key                  string
	Name                 string
	Bootloader           int64
	Firmware             int64
	RequireFactoryState  bool
	ExpectedFactoryState int
}

var dumpProfileTable = []dumpProfile{
	{
		Key:                  "WBS13",
		Name:                 dumpExpectedName,
		Bootloader:           dumpExpectedBootloader,
		Firmware:             dumpExpectedFirmware,
		RequireFactoryState:  true,
		ExpectedFactoryState: dumpExpectedFactoryState,
	},
	{
		Key:        "WBS08",
		Name:       "Body Scan",
		Bootloader: 12,
		Firmware:   3201,
	},
}

func matchDumpProfile(info dumpProbeInfo) (dumpProfile, bool) {
	for _, profile := range dumpProfileTable {
		if info.Name == profile.Name && info.Bootloader == profile.Bootloader && info.Firmware == profile.Firmware {
			return profile, true
		}
	}
	return dumpProfile{}, false
}

func checkDumpProfile(info dumpProbeInfo) (dumpProfile, bool, []string) {
	profile, matched := matchDumpProfile(info)
	if !matched {
		return dumpProfile{}, false, checkDumpPrerequisites(info)
	}
	if !profile.RequireFactoryState {
		return profile, true, nil
	}
	var problems []string
	if info.FactoryState == nil {
		problems = append(problems, fmt.Sprintf("factory-state TLV 0x012c absent or invalid, expected %d", profile.ExpectedFactoryState))
	} else if *info.FactoryState != profile.ExpectedFactoryState {
		problems = append(problems, fmt.Sprintf("probed factory-state %d, expected %d", *info.FactoryState, profile.ExpectedFactoryState))
	}
	return profile, true, problems
}

func dumpProfilesDescription() string {
	profiles := make([]string, 0, len(dumpProfileTable))
	for _, profile := range dumpProfileTable {
		if profile.RequireFactoryState {
			profiles = append(profiles, fmt.Sprintf("%s (name %q, bootloader %d, firmware %d, factory-state %d)",
				profile.Key, profile.Name, profile.Bootloader, profile.Firmware, profile.ExpectedFactoryState))
		} else {
			profiles = append(profiles, fmt.Sprintf("%s (name %q, bootloader %d, firmware %d; factory-state reported, not required)",
				profile.Key, profile.Name, profile.Bootloader, profile.Firmware))
		}
	}
	return strings.Join(profiles, "; ")
}
