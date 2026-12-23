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

// A new named volume takes the owner of its mount point in the image. A mount point the image does
// not have is made for root, and then init, which runs as 568:568, cannot write the secrets into it.
func TestTheImageHasEveryMountPointOfTheSecretVolumes(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	_, mkdir, ok := strings.Cut(read("Dockerfile.ci"), "\nRUN mkdir -p ")
	mkdir, _, ok2 := strings.Cut(mkdir, "\n\n")
	if !ok || !ok2 {
		t.Fatal("Dockerfile.ci has no RUN mkdir -p line")
	}
	made := strings.Fields(mkdir)
	mounts := regexp.MustCompile(`(?m)^      - secrets-[a-z-]+:(/secrets/[a-z-]+)`).FindAllStringSubmatch(read("deploy/docker-compose.yaml"), -1)
	if len(mounts) == 0 {
		t.Fatal("no secret volumes in the Compose file")
	}
	for _, m := range mounts {
		if !slices.Contains(made, "/out"+m[1]) {
			t.Errorf("Dockerfile.ci does not make %s", m[1])
		}
	}
}
