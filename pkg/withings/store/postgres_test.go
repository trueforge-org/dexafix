package yowstore

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

// openPostgres opens the stores in a schema of their own of DEXAFIX_TEST_POSTGRES_DSN (a URL).
func openPostgres(t *testing.T) (*sqlstore.Store, *SQL) {
	t.Helper()
	s := openPostgresAt(t, postgresSchema(t))
	return s, NewSQL(s.DB(), s.Sealer())
}

func openPostgresAt(t *testing.T, dsn string) *sqlstore.Store {
	t.Helper()
	s, err := sqlstore.Open(ctx, sqlstore.DriverPostgres, dsn, append(Options(), sqlstore.WithCipher(cipherOf(t, 1)))...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// postgresSchema makes an empty schema and returns the address of it.
func postgresSchema(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("DEXAFIX_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("DEXAFIX_TEST_POSTGRES_DSN is not set")
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	schema := fmt.Sprintf("yow_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec("DROP SCHEMA " + schema + " CASCADE") })
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

func TestPairingAndInvitationsOnPostgreSQL(t *testing.T) {
	_, y := openPostgres(t)
	if err := y.CreateInvitation(ctx, Invitation{TokenHash: "tok", UserID: 1, HouseholdID: 9, ExpiresAt: t0.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var used, paired atomic.Int32
	for i := range 8 {
		wg.Go(func() {
			if inv, err := y.ConsumeInvitation(ctx, "tok", "yow", "", t0); err == nil && inv.UserID == 1 && inv.HouseholdID == 9 {
				used.Add(1)
			}
			id := fmt.Sprintf("h%d", i)
			// Losers of a race for the one pairing of a user are refused by the unique index.
			if y.PairBridge(ctx, Bridge{HelperID: id, CredentialHash: id, UserID: 1, CreatedAt: t0, ExpiresAt: t0.Add(time.Hour)}, t0) == nil {
				paired.Add(1)
			}
		})
	}
	wg.Wait()
	if used.Load() != 1 || paired.Load() == 0 {
		t.Fatal(used.Load(), paired.Load())
	}
	b, err := y.BridgeOfUser(ctx, 1, 0, t0)
	if err != nil {
		t.Fatal(err)
	}
	if err := y.AcquireRun(ctx, b.HelperID, "run", t0, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := y.PairBridge(ctx, Bridge{HelperID: "new", CredentialHash: "new", UserID: 1, CreatedAt: t0, ExpiresAt: t0.Add(time.Hour)}, t0); !errors.Is(err, ErrLive) {
		t.Fatal(err)
	}
}

func TestTheFirmwareStoreOnPostgreSQL(t *testing.T) {
	s, y := openPostgres(t)
	f := image(0, 1<<16)
	for i := range f.Data {
		f.Data[i] = byte(i)
	}
	f.SHA256 = firmwareHash(f.Data)
	if err := y.PutFirmware(ctx, f); err != nil {
		t.Fatal(err)
	}
	// Writers at once do not pass the limit together.
	var wg sync.WaitGroup
	var stored atomic.Int32
	for i := range MaxFirmwareImages + 8 {
		wg.Go(func() {
			switch err := y.PutFirmware(ctx, image(byte(i+1), 3)); {
			case err == nil:
				stored.Add(1)
			case !errors.Is(err, ErrFirmwareFull):
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if stored.Load() != MaxFirmwareImages-1 {
		t.Fatal(stored.Load())
	}
	// `db copy` takes the images there and back.
	lite, z := open(t)
	if _, err := sqlstore.Copy(ctx, s, lite); err != nil {
		t.Fatal(err)
	}
	if got, err := z.Firmware(ctx, f.SHA256); err != nil || !bytes.Equal(got.Data, f.Data) {
		t.Fatal(err)
	}
	other, o := openPostgres(t)
	from := filepath.Join(t.TempDir(), "from.db")
	again, a := openAt(t, from, cipherOf(t, 1))
	if err := a.PutFirmware(ctx, f); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlstore.Copy(ctx, again, other); err != nil {
		t.Fatal(err)
	}
	if got, err := o.Firmware(ctx, f.SHA256); err != nil || !bytes.Equal(got.Data, f.Data) || !got.StoredAt.Equal(t0) {
		t.Fatal(err)
	}
	breakTable(t, s, "yow_firmware")
	if err := y.PutFirmware(ctx, f); err == nil {
		t.Fatal("no error without the table")
	}
}
