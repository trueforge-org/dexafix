package yowstore

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

var t0 = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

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

// openAt opens the main store at path with the YOW domain registered and a key, and returns it with
// the YOW store on its database.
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
	return openAt(t, filepath.Join(t.TempDir(), "y.db"), cipherOf(t, 1))
}

// breakTable renames a table away so that every query on it fails.
func breakTable(t *testing.T, s *sqlstore.Store, table string) {
	t.Helper()
	if err := s.ExecForTests(context.Background(), "ALTER TABLE "+table+" RENAME TO "+table+"_gone"); err != nil {
		t.Fatal(err)
	}
}

func scale(id int64, mac string) Scale {
	return Scale{DeviceID: id, MAC: mac, Model: "WBS13", Secret: "s3cret", HardwareVersion: 1, BootloaderVersion: 2,
		FirmwareVersion: 3, OwnerHost: "h.example", OwnerTransport: "https"}
}
