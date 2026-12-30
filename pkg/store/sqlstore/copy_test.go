package sqlstore

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

func TestCopyPreservesData(t *testing.T) {
	ctx := context.Background()
	src, err := Open(ctx, DriverSQLite, "file:"+filepath.Join(t.TempDir(), "src.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst := newStore(t)

	u, _ := src.CreateUser(ctx, "alice")
	if err := src.UpdateUserSettings(ctx, u.ID, store.UserSettings{AthleteDefault: true, MethodRanking: []string{models.MethodScale}}); err != nil {
		t.Fatal(err)
	}
	ext := "g1"
	at := time.Date(2024, 3, 1, 7, 30, 0, 0, time.UTC)
	if _, err := src.UpsertScaleReadings(ctx, u.ID, []models.ScaleReading{
		{MeasuredAt: at, WeightKg: f(80.5), ExternalID: &ext, Source: "withings", AthleteMode: true},
		{MeasuredAt: at.Add(time.Hour), WeightKg: f(80.1)},
	}); err != nil {
		t.Fatal(err)
	}
	d := &models.DexaScan{UserID: u.ID, MeasuredAt: at, WeightKg: f(81), BMDGCm2: f(1.2), Notes: "n"}
	if err := src.CreateDexaScan(ctx, d); err != nil {
		t.Fatal(err)
	}
	if err := src.PutIntegration(ctx, u.ID, "withings", []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}

	stats, err := Copy(ctx, src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if stats != (CopyStats{Users: 1, DexaScans: 1, ScaleReads: 2, Integrations: 1}) {
		t.Fatalf("stats = %+v", stats)
	}

	gu, _ := dst.GetUser(ctx, u.ID)
	wu, _ := src.GetUser(ctx, u.ID)
	if !reflect.DeepEqual(gu, wu) {
		t.Fatalf("user differs: %+v vs %+v", gu, wu)
	}
	gs, _ := dst.ListScaleReadings(ctx, u.ID)
	ws, _ := src.ListScaleReadings(ctx, u.ID)
	if !reflect.DeepEqual(gs, ws) {
		t.Fatalf("readings differ:\n%+v\n%+v", gs, ws)
	}
	gd, _ := dst.ListDexaScans(ctx, u.ID)
	wd, _ := src.ListDexaScans(ctx, u.ID)
	if !reflect.DeepEqual(gd, wd) {
		t.Fatalf("scans differ:\n%+v\n%+v", gd, wd)
	}
	// The body counter goes along, or the estimates of the copy would start again from version 0.
	gv, _ := dst.BodyVersion(ctx, u.ID)
	wv, _ := src.BodyVersion(ctx, u.ID)
	if wv == 0 || gv != wv {
		t.Fatalf("body version: copy %d, source %d", gv, wv)
	}
	if b, _ := dst.GetIntegration(ctx, u.ID, "withings"); string(b) != `{"a":1}` {
		t.Fatalf("integration = %s", b)
	}

	// New rows after the copy must get fresh ids.
	nu, err := dst.CreateUser(ctx, "bob")
	if err != nil || nu.ID <= u.ID {
		t.Fatalf("new user after copy: %+v %v", nu, err)
	}
}

func TestCopyRefusesNonEmptyTarget(t *testing.T) {
	ctx := context.Background()
	src, dst := newStore(t), func() *Store {
		s, err := Open(ctx, DriverSQLite, "file:"+filepath.Join(t.TempDir(), "d.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}()
	if _, err := dst.CreateUser(ctx, "existing"); err != nil {
		t.Fatal(err)
	}
	if _, err := Copy(ctx, src, dst); err == nil {
		t.Fatal("expected error for non-empty target")
	}
}

func TestCopyIncludesAccounts(t *testing.T) {
	ctx := context.Background()
	src, err := Open(ctx, DriverSQLite, "file:"+filepath.Join(t.TempDir(), "src.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst := newStore(t)

	height := 180.5
	u, err := src.CreateUserWithIdentity(ctx, "alice", "a@example.com", models.Identity{Provider: models.ProviderLocal, Secret: "hash"})
	if err != nil {
		t.Fatal(err)
	}
	if err := src.UpdateUserProfile(ctx, u.ID, "alice", "", "", "a@example.com", &height); err != nil {
		t.Fatal(err)
	}
	if err := src.CreateAccessToken(ctx, &models.AccessToken{UserID: u.ID, Name: "t", Prefix: "p", Hash: "h"}); err != nil {
		t.Fatal(err)
	}
	if err := src.PutSetting(ctx, "k", "v"); err != nil {
		t.Fatal(err)
	}
	if err := src.PutAuthProvider(ctx, models.AuthProvider{Slug: "g", Label: "G", Kind: models.ProviderKindOIDC, ClientID: "c"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Copy(ctx, src, dst); err != nil {
		t.Fatal(err)
	}

	got, err := dst.GetUser(ctx, u.ID)
	if err != nil || !got.IsAdmin() || got.Email != "a@example.com" || got.HeightCm == nil || *got.HeightCm != height {
		t.Fatalf("user: %+v %v", got, err)
	}
	if id, err := dst.GetIdentity(ctx, models.ProviderLocal, "1"); err != nil || id.Secret != "hash" {
		t.Fatalf("identity: %+v %v", id, err)
	}
	if _, err := dst.UserByTokenHash(ctx, "h"); err != nil {
		t.Fatalf("token: %v", err)
	}
	if v, err := dst.GetSetting(ctx, "k"); err != nil || v != "v" {
		t.Fatalf("setting: %q %v", v, err)
	}
	if p, err := dst.GetAuthProvider(ctx, "g"); err != nil || p.Label != "G" {
		t.Fatalf("provider: %+v %v", p, err)
	}
}

func TestLastAdminGuards(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	a, _ := s.CreateUser(ctx, "aa")
	b, _ := s.CreateUser(ctx, "bb")
	if !a.IsAdmin() || b.IsAdmin() {
		t.Fatalf("roles: %s %s", a.Role, b.Role)
	}
	if err := s.SetUserRole(ctx, a.ID, models.RoleUser); !errors.Is(err, store.ErrLastAdmin) {
		t.Fatalf("demote last: %v", err)
	}
	if err := s.DeleteUser(ctx, a.ID); !errors.Is(err, store.ErrLastAdmin) {
		t.Fatalf("delete last: %v", err)
	}
	if err := s.SetUserRole(ctx, 99, models.RoleUser); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	if err := s.SetUserRole(ctx, b.ID, models.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, a.ID); err != nil {
		t.Fatalf("delete with another admin: %v", err)
	}
}

// Spent single-use values and paused schedules go along: losing the first lets a second-step cookie
// that was used on the source be replayed on the target until it expires, losing the second restarts
// schedules that were paused for repeated failures.
func TestCopyCarriesSpentNoncesAndSchedules(t *testing.T) {
	ctx := context.Background()
	src, err := Open(ctx, DriverSQLite, "file:"+filepath.Join(t.TempDir(), "src.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst := newStore(t)
	u, err := src.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := src.PutJobSchedule(ctx, models.JobSchedule{UserID: u.ID, Kind: "withings.import", ConsecutiveFailures: 3, PausedReason: "too many failures"}); err != nil {
		t.Fatal(err)
	}
	live, gone := "still-valid", "long-expired"
	if first, err := src.UseNonce(ctx, live, time.Now().Add(time.Hour)); err != nil || !first {
		t.Fatal(first, err)
	}
	if _, err := src.db.ExecContext(ctx, `INSERT INTO used_nonces (nonce, expires_at) VALUES (?, ?)`, gone, time.Now().UTC().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	// The target already holds one of the values (it was used briefly): that is not a conflict.
	if _, err := dst.UseNonce(ctx, live, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	stats, err := Copy(ctx, src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Schedules != 1 || stats.Nonces != 1 {
		t.Fatalf("stats %+v", stats)
	}
	sc, err := dst.GetJobSchedule(ctx, u.ID, "withings.import")
	if err != nil || sc.PausedReason != "too many failures" || sc.ConsecutiveFailures != 3 {
		t.Fatalf("schedule %+v %v", sc, err)
	}
	if seen, err := dst.NonceSeen(ctx, live); err != nil || !seen {
		t.Errorf("a spent value can be used again on the target: %v %v", seen, err)
	}
	if seen, _ := dst.NonceSeen(ctx, gone); seen {
		t.Error("an expired value was copied")
	}
}

func TestCopyTakesSharesAndProvenAddresses(t *testing.T) {
	ctx := context.Background()
	src := openFile(t, filepath.Join(t.TempDir(), "src.db"), WithCipher(testCipher(t, 1)))
	dst := newStore(t)
	dst.cipher, dst.BodyStore.cipher = src.cipher, src.BodyStore.cipher
	owner := account(t, src, "owner", "owner@example.com")
	friend := account(t, src, "friend", "friend@example.com")
	accepted := mustShare(t, src, owner, "friend@example.com", "a")
	if err := src.AcceptShare(ctx, friend, accepted.ID, false); err != nil {
		t.Fatal(err)
	}
	mustShare(t, src, owner, "later@example.com", "b")
	if err := src.SetEmailVerified(ctx, owner, "owner@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := src.CreateEmailVerification(ctx, "v", friend, "friend@example.com", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	if _, err := Copy(ctx, src, dst); err != nil {
		t.Fatal(err)
	}
	want, err := src.ListShares(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	got, err := dst.ListShares(ctx, owner)
	if err != nil || len(got) != 2 || !reflect.DeepEqual(got, want) {
		t.Fatalf("shares differ: %v\n%+v\n%+v", err, got, want)
	}
	if _, err := dst.ShareByToken(ctx, "b"); err != nil {
		t.Errorf("the link of the pending share: %v", err)
	}
	if u, err := dst.GetUser(ctx, owner); err != nil || u.EmailVerifiedAt == nil {
		t.Errorf("the proof of the address: %+v %v", u, err)
	}
	// Verification links are not copied, like password reset links.
	if _, err := dst.ConfirmEmail(ctx, "v"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("verification link: %v", err)
	}
}
