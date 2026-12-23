package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Which container can reach which is a security boundary (docs/developer/12-yow-design.md 15.1): the
// YOW gateway sees the api only, and nothing but the api and the database users see the readings.
// The file is read by line, since no YAML library is a dependency.
func TestEveryServiceOfTheComposeFileIsOnExactlyItsNetworks(t *testing.T) {
	want := map[string]string{
		"init": "", "db": "data", "db-setup": "data", "valkey": "state",
		"api": "bodylink data link state yowlink", "body": "bodylink data", "web": "link public",
		"worker-withings": "egress link", "worker-strengthlevel": "egress link",
		"worker-oidc": "egress link", "worker-mail": "egress link", "worker-yow-capture": "egress link",
		"worker-yow-firmware": "egress link",
		"yow":                 "yow-public yowlink",
	}
	b, err := os.ReadFile("deploy/docker-compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	_, services, ok := strings.Cut(string(b), "\nservices:\n")
	services, _, ok2 := strings.Cut(services, "\nnetworks:\n")
	if !ok || !ok2 {
		t.Fatal("no services or networks section")
	}
	name := regexp.MustCompile(`^  ([a-z0-9-]+):\s*$`)
	got := map[string]string{}
	current := ""
	for _, line := range strings.Split(services, "\n") {
		if m := name.FindStringSubmatch(line); m != nil {
			current, got[m[1]] = m[1], "?" // neither a list nor network_mode: the default network
		} else if list, ok := strings.CutPrefix(line, "    networks: ["); ok {
			list, _, _ = strings.Cut(list, "]")
			nets := strings.Split(list, ", ")
			slices.Sort(nets)
			got[current] = strings.Join(nets, " ")
		} else if line == "    network_mode: none" {
			got[current] = ""
		}
	}
	for s, nets := range got {
		if w, ok := want[s]; !ok || w != nets {
			t.Errorf("service %s is on %q, want %q (known: %v)", s, nets, w, ok)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d services, want %d", len(got), len(want))
	}
}
