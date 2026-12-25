package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Which container can reach which is a security boundary (docs/developer/12-yow-design.md 15.1): the
// YOW gateway sees the api only, web and the workers share no network, and nothing but the api and
// the database users see the readings.
// The file is read by line, since no YAML library is a dependency.
func TestEveryServiceOfTheComposeFileIsOnExactlyItsNetworks(t *testing.T) {
	want := map[string]string{
		"init": "", "db": "data", "db-setup": "data", "valkey": "state",
		"api": "bodylink data link state workerlink yowlink", "body": "bodylink data", "web": "link public",
		"worker-withings": "egress workerlink", "worker-strengthlevel": "egress workerlink",
		"worker-oidc": "egress workerlink", "worker-mail": "egress workerlink", "worker-yow-capture": "egress workerlink",
		"worker-yow-firmware": "egress workerlink", "worker-yow-patch": "workerlink",
		"yow": "yow-public yowlink",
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

// What the list of networks does not say: which of them have no way out, how the one that publishes
// the YOW gateway's ports is kept from reaching the internet, and who publishes a port at all.
func TestTheNetworksOfTheComposeFileKeepTheirIsolation(t *testing.T) {
	b, err := os.ReadFile("deploy/docker-compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// Comments say nothing to Compose.
	file := regexp.MustCompile(`(?m)^\s*#.*\n|[ \t]+#.*$`).ReplaceAllString(string(b), "")
	_, rest, ok := strings.Cut(file, "\nservices:\n")
	services, networks, ok2 := strings.Cut(rest, "\nnetworks:\n")
	networks, _, ok3 := strings.Cut(networks, "\nvolumes:\n")
	if !ok || !ok2 || !ok3 {
		t.Fatal("no services, networks or volumes section")
	}
	// block returns the lines indented below "  name:".
	block := func(section, name string) string {
		m := regexp.MustCompile(`(?m)^  ` + name + `:.*\n((?:(?:    .*)?\n)*)`).FindStringSubmatch(section + "\n")
		if m == nil {
			t.Fatalf("no %s", name)
		}
		return m[0]
	}
	for _, n := range []string{"data", "state", "link", "workerlink", "bodylink", "yowlink"} {
		if !strings.Contains(block(networks, n), "internal: true") {
			t.Errorf("network %s is not internal", n)
		}
	}
	for _, want := range []string{
		`com.docker.network.bridge.enable_ip_masquerade: "false"`,
		// The documented firewall rules name the bridge.
		`com.docker.network.bridge.name: ${DEXAFIX_YOW_BRIDGE:-dexafix-yow}`,
	} {
		if !strings.Contains(block(networks, "yow-public"), want) {
			t.Errorf("network yow-public lacks %q", want)
		}
	}
	if !strings.Contains(block(services, "yow"), "\n    dns: [127.0.0.1]\n") {
		t.Error("the gateway can look up outside names")
	}
	for _, m := range regexp.MustCompile(`(?m)^  ([a-z0-9-]+):\s*$`).FindAllStringSubmatch(services, -1) {
		if publishes := strings.Contains(block(services, m[1]), "\n    ports:"); publishes != (m[1] == "web" || m[1] == "yow") {
			t.Errorf("service %s publishes a port: %v", m[1], publishes)
		}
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

// ./secrets on the host holds the encryption keys and the private key of this deployment's own CA.
// Only init may see it, and it must be a folder of the host, which `docker compose down -v` keeps.
func TestOnlyInitSeesTheHostsSecretsFolder(t *testing.T) {
	b, err := os.ReadFile("deploy/docker-compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	file := string(b)
	if strings.Count(file, "- ./secrets:") != 1 || strings.Count(file, "      - ./secrets:/secrets/host\n") != 1 {
		t.Error("./secrets must be mounted once, in init")
	}
	_, init, _ := strings.Cut(file, "\n  init:\n    <<:")
	init, _, _ = strings.Cut(init, "\n  db:\n")
	if !strings.Contains(init, "- ./secrets:/secrets/host\n") {
		t.Error("init does not have ./secrets of the host")
	}
	if strings.Contains(file, "/ca_key") {
		t.Error("a container is told where the CA's private key is")
	}
}
