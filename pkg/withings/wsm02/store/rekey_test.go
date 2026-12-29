package matstore

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

// The sealed columns are registered with the main store, so `db rekey` moves them to a new key, and
// the contexts it passes are the ones the store seals with.
func TestSealedColumnsAreRekeyed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rk.db")
	s, y := openAt(t, path, cipherOf(t, 1))
	sharedDevice(t, s, 7)
	d := mat(7, macA)
	if err := y.AddDevice(ctx, d, t0); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s, _ = openAt(t, path, cipherOf(t, 2, 1))
	dry, err := s.Rekey(ctx, true)
	if err != nil || dry.Domains != 2 { // secret and account_secret
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if done, err := s.Rekey(ctx, false); err != nil || done.Domains != 2 {
		t.Fatalf("rekey: %+v %v", done, err)
	}
	s.Close()

	_, y = openAt(t, path, cipherOf(t, 2))
	got, err := y.DeviceByID(ctx, 7)
	if err != nil || got.Secret != d.Secret || got.AccountSecret != d.AccountSecret {
		t.Fatalf("after rekey: %+v %v", got, err)
	}
}

func TestCopyCarriesTheDomain(t *testing.T) {
	src, sy := open(t)
	newMat(t, src, sy, 7)
	if err := sy.SetSleeper(ctx, 7, 100, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := sy.IssueCode(ctx, "a", "c1", t0); err != nil {
		t.Fatal(err)
	}
	if err := sy.CreateSession(ctx, Session{TokenHash: "h1", DeviceID: 7, AddrKey: "a", ExpiresAt: t0.Add(2 * time.Hour)}, t0); err != nil {
		t.Fatal(err)
	}
	dst, dy := open(t)
	stats, err := sqlstore.Copy(ctx, src, dst)
	if err != nil || stats.Domains != 4 {
		t.Fatalf("copy: %+v %v", stats, err)
	}
	got, err := dy.DeviceByID(ctx, 7)
	if err != nil || got.Secret != "s3cret-"+macOf(7) || got.AccountSecret != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("device after copy: %+v %v", got, err)
	}
	if sl, err := dy.Sleepers(ctx, 7); err != nil || len(sl) != 1 || sl[0].UserID != 100 {
		t.Fatalf("sleepers after copy: %+v %v", sl, err)
	}
	if lc, err := dy.LiveCodes(ctx, t0); err != nil || len(lc) != 1 || lc[0].Code != "c1" {
		t.Fatalf("codes after copy: %+v %v", lc, err)
	}
	if sess, err := dy.Session(ctx, "h1", t0); err != nil || sess.DeviceID != 7 {
		t.Fatalf("session after copy: %+v %v", sess, err)
	}
}
