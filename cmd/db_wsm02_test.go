package cmd

import (
	"strings"
	"testing"
)

// The Sleep mat tables are a domain of their own that the db commands know about: status shows it,
// down --domain rolls it back and copy carries its rows.
func TestDBCommandsCoverTheWSM02Domain(t *testing.T) {
	t.Cleanup(func() { dbMigrateCmd.Flags().Set("domain", "") })
	from, to := newDSN(t), newDSN(t)
	src := openForTests(t, from, dbDomainOptions...)
	for _, q := range []string{
		"INSERT INTO shared_devices (id, kind, created_at, updated_at) VALUES (7, 'wsm02-sleep', '2026-03-01', '2026-03-01')",
		"INSERT INTO wsm02_devices (device_id, mac, created_at, updated_at) VALUES (7, 'AABBCCDDEEFF', '2026-03-01', '2026-03-01')",
	} {
		if err := src.ExecForTests(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	out, _, err := run(t, "db", "migrate", "status", "--dsn", from)
	if err != nil || !strings.Contains(out, "[wsm02]") {
		t.Fatalf("status: %q %v", out, err)
	}
	if _, _, err := run(t, "db", "copy", "--from-dsn", from, "--to-driver", "sqlite", "--to-dsn", to); err != nil {
		t.Fatal(err)
	}
	dst := openForTests(t, to, dbDomainOptions...)
	if err := dst.ExecForTests(t.Context(), "INSERT INTO wsm02_devices (device_id, mac, created_at, updated_at) VALUES (7, 'AABBCCDDEEFF', '2026-03-01', '2026-03-01')"); err == nil {
		t.Fatal("the mat did not arrive")
	}
	out, _, err = run(t, "db", "migrate", "down", "--domain", "wsm02", "--yes", "--dsn", from)
	if err != nil || !strings.Contains(out, "(wsm02)") {
		t.Fatalf("down: %q %v", out, err)
	}
}
