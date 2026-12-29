package matstore

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

var (
	ctx = context.Background()
	t0  = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
)

const (
	macA = "AABBCCDDEEFF"
	macB = "001122334455"
)

func cipherOf(t *testing.T, cur byte, prev ...byte) *sqlstore.Cipher {
	t.Helper()
	key := func(b byte) []byte { return bytes.Repeat([]byte{b}, sqlstore.KeySize) }
	var p [][]byte
	for _, b := range prev {
		p = append(p, key(b))
	}
	c, err := sqlstore.NewCipher(key(cur), p...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// openAt opens the main store at path with the WSM02 domain registered and a key, and returns it
// with the WSM02 store on its database.
func openAt(t *testing.T, path string, c *sqlstore.Cipher) (*sqlstore.Store, *SQL) {
	t.Helper()
	opts := append(Options(), sqlstore.WithCipher(c))
	s, err := sqlstore.Open(context.Background(), sqlstore.DriverSQLite, "file:"+path, opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, NewSQL(s.DB(), s.Sealer())
}

func open(t *testing.T) (*sqlstore.Store, *SQL) {
	t.Helper()
	return openAt(t, filepath.Join(t.TempDir(), "m.db"), cipherOf(t, 1))
}

// breakTable renames a table away so that every query on it fails.
func breakTable(t *testing.T, s *sqlstore.Store, table string) {
	t.Helper()
	if err := s.ExecForTests(context.Background(), "ALTER TABLE "+table+" RENAME TO "+table+"_gone"); err != nil {
		t.Fatal(err)
	}
}

// sharedDevice inserts a generic shared device with a fixed id, as the backend would before a mat is
// added to it.
func sharedDevice(t *testing.T, s *sqlstore.Store, id int64) {
	t.Helper()
	if err := s.ExecForTests(ctx, "INSERT INTO shared_devices (id, kind, created_at, updated_at) VALUES (?, ?, ?, ?)",
		id, "wsm02-sleep", t0, t0); err != nil {
		t.Fatal(err)
	}
}

func macOf(id int64) string { return fmt.Sprintf("%012X", id) }

// newMat adds the shared device and the mat row for a test.
func newMat(t *testing.T, s *sqlstore.Store, y *SQL, id int64) Device {
	t.Helper()
	sharedDevice(t, s, id)
	d := mat(id, macOf(id))
	if err := y.AddDevice(ctx, d, t0); err != nil {
		t.Fatal(err)
	}
	return d
}

func mat(id int64, mac string) Device {
	return Device{DeviceID: id, MAC: mac, Secret: "s3cret-" + mac, AccountSecret: "0123456789abcdef0123456789abcdef",
		Firmware: 6201, Bootloader: 6, GATTLayout: "model-63", Settings: `{"mm":true}`, State: StatePending}
}
