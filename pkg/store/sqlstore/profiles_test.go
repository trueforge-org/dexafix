package sqlstore

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// profileRig is a household of an owner with one profile.
type profileRig struct {
	st          *Store
	owner, root models.User
	house       models.Household
	kid         models.User
}

func newProfileRig(t *testing.T) *profileRig {
	t.Helper()
	ctx := context.Background()
	st := newStore(t)
	root, err := st.CreateUser(ctx, "root")
	if err != nil {
		t.Fatal(err)
	}
	owner, err := st.CreateUser(ctx, "alex")
	if err != nil {
		t.Fatal(err)
	}
	h, err := st.CreateHousehold(ctx, models.Household{Name: "Home", CreatedBy: owner.ID}, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	height, birth := 120.5, time.Date(2018, 3, 4, 10, 0, 0, 0, time.UTC)
	kid, err := st.CreateProfile(ctx, owner.ID, store.Profile{HouseholdID: h.ID, Name: " Robin ", HeightCm: &height, BirthDate: &birth, Sex: models.SexFemale, Timezone: "Europe/Amsterdam"})
	if err != nil {
		t.Fatal(err)
	}
	return &profileRig{st: st, owner: owner, root: root, house: h, kid: kid}
}

func (r *profileRig) exists(t *testing.T, id int64) bool {
	t.Helper()
	_, err := r.st.GetUser(context.Background(), id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	return err == nil
}

func TestAProfileIsAMemberThatIsNoAccount(t *testing.T) {
	r, ctx := newProfileRig(t), context.Background()
	got, err := r.st.GetUser(ctx, r.kid.ID)
	if err != nil || !got.IsProfile() || got.ProfileHousehold != r.house.ID || got.FirstName != "Robin" || *got.HeightCm != 120.5 ||
		got.BirthDate.Format("2006-01-02") != "2018-03-04" || got.Sex != models.SexFemale || got.Timezone != "Europe/Amsterdam" || got.Role != models.RoleUser || got.Email != "" {
		t.Fatalf("%+v %v", got, err)
	}
	m, err := r.st.GetHouseholdMember(ctx, r.house.ID, r.kid.ID)
	if err != nil || m.Owner || m.State != models.HouseholdMemberActive {
		t.Fatalf("%+v %v", m, err)
	}
	accounts, err := r.st.ListUsers(ctx)
	if err != nil || len(accounts) != 2 {
		t.Fatal(accounts, err)
	}
	for _, household := range []int64{0, r.house.ID} {
		ps, err := r.st.ListProfiles(ctx, household)
		if err != nil || len(ps) != 1 || ps[0].ID != r.kid.ID {
			t.Fatal(ps, err)
		}
	}
	if ps, err := r.st.ListProfiles(ctx, r.house.ID+1); err != nil || len(ps) != 0 {
		t.Fatal(ps, err)
	}
	if st, err := r.st.Stats(ctx); err != nil || st.Users != 2 {
		t.Fatal(st.Users, err)
	}
}

func TestNoWayOfSigningInAcceptsAProfile(t *testing.T) {
	r, ctx := newProfileRig(t), context.Background()
	id, later := r.kid.ID, time.Now().Add(time.Hour)
	other, err := r.st.CreateHousehold(ctx, models.Household{Name: "Cabin", CreatedBy: r.root.ID}, r.root.ID)
	if err != nil {
		t.Fatal(err)
	}
	doors := map[string]func() error{
		"identity": func() error {
			return r.st.PutIdentity(ctx, models.Identity{UserID: id, Provider: models.ProviderLocal, Subject: "x", Secret: "hash"})
		},
		"session": func() error { return r.st.CreateSession(ctx, "s", id, "test", later) },
		"token": func() error {
			return r.st.CreateAccessToken(ctx, &models.AccessToken{UserID: id, Name: "n", Prefix: "p", Hash: "h"})
		},
		"two-step":       func() error { return r.st.PutPendingTOTP(ctx, id, "secret") },
		"passkey handle": func() error { _, err := r.st.EnsurePasskeyHandle(ctx, id); return err },
		"passkey": func() error {
			return r.st.AddPasskey(ctx, models.Passkey{CredentialID: "c", UserID: id, Name: "n", Credential: "{}"})
		},
		"reset":    func() error { return r.st.CreatePasswordReset(ctx, "r", id, nil, later) },
		"address":  func() error { return r.st.UpdateUserProfile(ctx, id, "robin", "", "", "kid@example.com", nil) },
		"admin":    func() error { return r.st.SetUserRole(ctx, id, models.RoleAdmin) },
		"plain":    func() error { return r.st.SetUserRole(ctx, id, models.RoleUser) },
		"delete":   func() error { return r.st.DeleteUser(ctx, id) },
		"login":    func() error { return r.st.PutIntegration(ctx, id, "withings", []byte("{}")) },
		"sync":     func() error { return r.st.SetUserStrengthLevelAuto(ctx, id, true) },
		"bulk":     func() error { return r.st.SetUserStrengthLevelBulk(ctx, id, true) },
		"withings": func() error { return r.st.SetUserWithingsAutoAllowed(ctx, id, true) },
		"priority": func() error { return r.st.SetUserJobPriority(ctx, id, 1) },
		"own household": func() error {
			_, err := r.st.CreateHousehold(ctx, models.Household{Name: "Kid's", CreatedBy: r.root.ID}, id)
			return err
		},
		"invite elsewhere": func() error {
			return r.st.InviteHouseholdMember(ctx, r.root.ID, models.HouseholdMember{HouseholdID: other.ID, UserID: id, State: models.HouseholdMemberActive})
		},
		"owner":  func() error { return r.st.SetHouseholdMemberOwner(ctx, r.owner.ID, r.house.ID, id, true) },
		"remove": func() error { return r.st.RemoveHouseholdMember(ctx, r.owner.ID, r.house.ID, id) },
	}
	for name, door := range doors {
		if err := door(); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The database refuses a role, an address and a passkey handle by itself.
	for _, set := range []string{"role = 'admin'", "email = 'x'", "email_lookup = 'x'", "passkey_handle = 'x'"} {
		if err := r.st.ExecForTests(ctx, "UPDATE users SET "+set+" WHERE id = ?", id); err == nil {
			t.Error("the database took", set)
		}
	}
	// Rows that got in some other way open nothing.
	for _, q := range []string{
		"INSERT INTO sessions (token_hash, user_id, method, created_at, expires_at) VALUES ('s', ?, 'x', ?, ?)",
		"INSERT INTO access_tokens (user_id, name, prefix, token_hash, created_at) VALUES (?, 'n', 'p', 'h', ?)",
		"INSERT INTO password_resets (token_hash, user_id, created_at, expires_at) VALUES ('r', ?, ?, ?)",
	} {
		args := []any{id, later.UTC(), later.UTC()}
		if err := r.st.ExecForTests(ctx, q, args[:1+countLater(q)]...); err != nil {
			t.Fatal(err)
		}
	}
	for name, find := range map[string]func() (models.User, error){
		"session": func() (models.User, error) { return r.st.UserBySession(ctx, "s") },
		"token":   func() (models.User, error) { u, _, err := r.st.UserByTokenHash(ctx, "h"); return u, err },
		"reset":   func() (models.User, error) { return r.st.PasswordResetUser(ctx, "r") },
		"e-mail":  func() (models.User, error) { return r.st.GetUserByEmail(ctx, "") },
		"passkey": func() (models.User, error) { return r.st.UserByPasskeyHandle(ctx, "") },
	} {
		if u, err := find(); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: %+v %v", name, u, err)
		}
	}
}

// countLater is how many times of the statement follow the user id.
func countLater(q string) int { return strings.Count(q, "?") - 1 }

func TestOnlyOwnersMakeChangeAndRemoveProfiles(t *testing.T) {
	r, ctx := newProfileRig(t), context.Background()
	ok := store.Profile{HouseholdID: r.house.ID, Name: "Sasha", Timezone: "UTC"}
	for name, actor := range map[string]int64{"an administrator": r.root.ID, "the profile": r.kid.ID, "a stranger": 999999} {
		if _, err := r.st.CreateProfile(ctx, actor, ok); !errors.Is(err, store.ErrNotOwner) {
			t.Error(name, "creates", err)
		}
		if err := r.st.UpdateProfile(ctx, actor, r.kid.ID, ok); !errors.Is(err, store.ErrNotOwner) {
			t.Error(name, "changes", err)
		}
		if err := r.st.DeleteProfile(ctx, actor, r.house.ID, r.kid.ID); !errors.Is(err, store.ErrNotOwner) {
			t.Error(name, "removes", err)
		}
	}
	missing := ok
	missing.HouseholdID += 9
	if _, err := r.st.CreateProfile(ctx, r.owner.ID, missing); !errors.Is(err, store.ErrNotFound) {
		t.Error("no household", err)
	}
	nan, future := math.NaN(), time.Now().Add(48*time.Hour)
	for name, change := range map[string]func(p *store.Profile){
		"no name":      func(p *store.Profile) { p.Name = "  " },
		"a long name":  func(p *store.Profile) { p.Name = strings.Repeat("a", 200) },
		"a height":     func(p *store.Profile) { p.HeightCm = &nan },
		"a sex":        func(p *store.Profile) { p.Sex = "x" },
		"a birth date": func(p *store.Profile) { p.BirthDate = &future },
		"a time zone":  func(p *store.Profile) { p.Timezone = "Mars/Olympus" },
	} {
		p := ok
		change(&p)
		if _, err := r.st.CreateProfile(ctx, r.owner.ID, p); !errors.Is(err, store.ErrInvalid) {
			t.Error(name, err)
		}
		if name != "a time zone" {
			if err := r.st.UpdateProfile(ctx, r.owner.ID, r.kid.ID, p); !errors.Is(err, store.ErrInvalid) {
				t.Error("changing", name, err)
			}
		}
	}
	if err := r.st.UpdateProfile(ctx, r.owner.ID, r.owner.ID, ok); !errors.Is(err, store.ErrNotFound) {
		t.Error("an account is no profile", err)
	}
	if err := r.st.DeleteProfile(ctx, r.owner.ID, r.house.ID, r.owner.ID); !errors.Is(err, store.ErrNotFound) {
		t.Error("an account is not removed", err)
	}
	if err := r.st.UpdateProfile(ctx, r.owner.ID, r.kid.ID, ok); err != nil {
		t.Fatal(err)
	}
	if got, err := r.st.GetUser(ctx, r.kid.ID); err != nil || got.FirstName != "Sasha" || got.HeightCm != nil || got.BirthDate != nil || got.Sex != "" || got.Timezone != "Europe/Amsterdam" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestProfilesCountAmongTheMembersOfAHousehold(t *testing.T) {
	r, ctx := newProfileRig(t), context.Background()
	p := store.Profile{HouseholdID: r.house.ID, Name: "Guest", Timezone: "UTC"}
	for i := 2; i < store.MaxHouseholdMembers; i++ {
		if _, err := r.st.CreateProfile(ctx, r.owner.ID, p); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := r.st.CreateProfile(ctx, r.owner.ID, p); !errors.Is(err, store.ErrHouseholdFull) {
		t.Fatal(err)
	}
	err := r.st.InviteHouseholdMember(ctx, r.root.ID, models.HouseholdMember{HouseholdID: r.house.ID, UserID: r.root.ID, State: models.HouseholdMemberActive})
	if !errors.Is(err, store.ErrHouseholdFull) {
		t.Fatal(err)
	}
}

// moveOf records a move to the profile and a waiting weigh-in that names it.
func (r *profileRig) moveOf(t *testing.T) (device int64) {
	t.Helper()
	ctx := context.Background()
	d, err := r.st.CreateSharedDevice(ctx, models.SharedDevice{Kind: "scale", Label: "Bathroom", HouseholdID: r.house.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.RecordDeviceMove(ctx, models.DeviceMove{DeviceID: d.ID, ReadingID: 1, FromUser: r.owner.ID, ToUser: r.kid.ID, ByUser: r.owner.ID}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.AddUnattributedRef(ctx, models.UnattributedRef{ID: 1, DeviceID: d.ID, MeasuredAt: time.Now(), Candidates: []int64{r.kid.ID, r.owner.ID}}); err != nil {
		t.Fatal(err)
	}
	return d.ID
}

func (r *profileRig) gone(t *testing.T, device int64) {
	t.Helper()
	ctx := context.Background()
	if r.exists(t, r.kid.ID) {
		t.Error("the profile is still there")
	}
	if ms, err := r.st.ListDeviceMoves(ctx, device, 0); err != nil || len(ms) != 0 {
		t.Error(ms, err)
	}
	if ref, err := r.st.GetUnattributedRef(ctx, 1); err != nil || slices.Contains(ref.Candidates, r.kid.ID) {
		t.Error(ref, err)
	}
}

func TestRemovingAProfileTakesWhatNamesIt(t *testing.T) {
	r, ctx := newProfileRig(t), context.Background()
	d := r.moveOf(t)
	away, err := r.st.RecordDeviceMove(ctx, models.DeviceMove{DeviceID: d, ReadingID: 2, FromUser: r.kid.ID, ToUser: r.owner.ID, ByUser: r.owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.st.DeleteProfile(ctx, r.owner.ID, r.house.ID, r.kid.ID); err != nil {
		t.Fatal(err)
	}
	// Only what gave somebody else a reading is left, so that it can still be sent back.
	ms, err := r.st.ListDeviceMoves(ctx, d, 0)
	if err != nil || len(ms) != 1 || ms[0].ID != away.ID || ms[0].FromUser != 0 || ms[0].ToUser != r.owner.ID {
		t.Fatal(ms, err)
	}
	if err := r.st.MarkDeviceMoveUndone(ctx, away.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.GetUnattributedRef(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if r.exists(t, r.kid.ID) {
		t.Error("the profile is still there")
	}
	if _, err := r.st.GetHouseholdMember(ctx, r.house.ID, r.kid.ID); !errors.Is(err, store.ErrNotFound) {
		t.Error(err)
	}
}

func TestProfilesGoWithTheirHouseholdAndNeverStayAlone(t *testing.T) {
	ctx := context.Background()
	t.Run("the household is deleted", func(t *testing.T) {
		r := newProfileRig(t)
		d := r.moveOf(t)
		if err := r.st.DeleteHousehold(ctx, r.house.ID); err != nil {
			t.Fatal(err)
		}
		r.gone(t, d)
	})
	t.Run("the account of the last person is deleted", func(t *testing.T) {
		r := newProfileRig(t)
		d := r.moveOf(t)
		if err := r.st.DeleteUser(ctx, r.owner.ID); err != nil {
			t.Fatal(err)
		}
		r.gone(t, d)
		if _, err := r.st.GetHousehold(ctx, r.house.ID); !errors.Is(err, store.ErrNotFound) {
			t.Error("the household stayed", err)
		}
	})
	t.Run("another account stays", func(t *testing.T) {
		r := newProfileRig(t)
		if err := r.st.InviteHouseholdMember(ctx, r.owner.ID, models.HouseholdMember{HouseholdID: r.house.ID, UserID: r.root.ID, State: models.HouseholdMemberActive}); err != nil {
			t.Fatal(err)
		}
		if err := r.st.DeleteUser(ctx, r.owner.ID); err != nil {
			t.Fatal(err)
		}
		if !r.exists(t, r.kid.ID) {
			t.Fatal("the profile of an ownerless household is kept until it has an owner")
		}
		// The last account leaving an ownerless household ends it too.
		if err := r.st.RemoveHouseholdMember(ctx, r.root.ID, r.house.ID, r.root.ID); err != nil {
			t.Fatal(err)
		}
		if r.exists(t, r.kid.ID) {
			t.Error("the profile stayed without anybody")
		}
	})
}

func TestAnAccountStillBecomesTheAdministratorWhenOnlyProfilesAreOlder(t *testing.T) {
	r, ctx := newProfileRig(t), context.Background()
	if err := r.st.ExecForTests(ctx, "DELETE FROM users WHERE profile_household_id IS NULL"); err != nil {
		t.Fatal(err)
	}
	if has, err := r.st.HasUsers(ctx); err != nil || has {
		t.Fatal(has, err)
	}
	u, err := r.st.CreateUser(ctx, "fresh")
	if err != nil || !u.IsAdmin() {
		t.Fatal(u.Role, err)
	}
}

func TestProfileQueriesFailWithTheDatabase(t *testing.T) {
	r, ctx := newProfileRig(t), context.Background()
	p := store.Profile{HouseholdID: r.house.ID, Name: "Guest", Timezone: "UTC"}
	rename := func(table string, call func() error) {
		t.Helper()
		if err := r.st.ExecForTests(ctx, "ALTER TABLE "+table+" RENAME TO broken"); err != nil {
			t.Fatal(err)
		}
		if err := call(); err == nil {
			t.Error(table, "did not fail")
		}
		if err := r.st.ExecForTests(ctx, "ALTER TABLE broken RENAME TO "+table); err != nil {
			t.Fatal(err)
		}
	}
	rename("users", func() error { _, err := r.st.ListProfiles(ctx, 0); return err })
	rename("users", func() error { return r.st.PutIdentity(ctx, models.Identity{UserID: r.kid.ID}) })
	rename("households", func() error { _, err := r.st.CreateProfile(ctx, r.owner.ID, p); return err })
	rename("users", func() error { _, err := r.st.CreateProfile(ctx, r.owner.ID, p); return err })
	rename("users", func() error { return r.st.DeleteProfile(ctx, r.owner.ID, r.house.ID, r.kid.ID) })
	rename("users", func() error { return r.st.DeleteHousehold(ctx, r.house.ID) })
	rename("device_moves", func() error { return r.st.DeleteProfile(ctx, r.owner.ID, r.house.ID, r.kid.ID) })
	rename("device_moves", func() error { return r.st.DeleteHousehold(ctx, r.house.ID) })
	rename("unattributed_refs", func() error { return r.st.DeleteProfile(ctx, r.owner.ID, r.house.ID, r.kid.ID) })
}

// A profile's sealed values follow a key rotation and a copy to another database.
func TestAProfileFollowsARekeyAndACopy(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "a.db")
	s := openFile(t, path, WithCipher(cipherWith(t, 1)))
	owner, err := s.CreateUser(ctx, "alex")
	if err != nil {
		t.Fatal(err)
	}
	h, err := s.CreateHousehold(ctx, models.Household{Name: "Home", CreatedBy: owner.ID}, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	born := day(2019, 5, 6)
	kid, err := s.CreateProfile(ctx, owner.ID, store.Profile{HouseholdID: h.ID, Name: "Robin", BirthDate: &born, Sex: models.SexMale, Timezone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = openFile(t, path, WithCipher(cipherWith(t, 2, 1)))
	if _, err := s.Rekey(ctx, false); err != nil {
		t.Fatal(err)
	}
	s.Close()
	src := openFile(t, path, WithCipher(cipherWith(t, 2)))
	dst := openFile(t, filepath.Join(t.TempDir(), "b.db"), WithCipher(cipherWith(t, 2)))
	if _, err := Copy(ctx, src, dst); err != nil {
		t.Fatal(err)
	}
	got, err := dst.GetUser(ctx, kid.ID)
	if err != nil || got.ProfileHousehold != h.ID || got.Sex != models.SexMale || got.BirthDate == nil || !got.BirthDate.Equal(born) {
		t.Fatalf("%+v %v", got, err)
	}
	if err := dst.ExecForTests(ctx, "UPDATE users SET birth_date = 'enc:garbage' WHERE id = ?", kid.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.ListProfiles(ctx, h.ID); err == nil {
		t.Fatal("a sealed value no key opens was listed")
	}
}

func TestTheProfilesMigrationGoesDownAndUpAgain(t *testing.T) {
	r, ctx := newProfileRig(t), context.Background()
	if _, err := r.st.MigrateTo(ctx, 13); err != nil {
		t.Fatalf("down: %v", err)
	}
	if _, err := r.st.db.ExecContext(ctx, "SELECT profile_household_id FROM users"); err == nil {
		t.Fatal("the column is still there")
	}
	if n := rawColumn(t, r.st, "SELECT CAST(COUNT(*) AS TEXT) FROM users"); n != "2" {
		t.Fatal("the accounts, and no profile:", n)
	}
	if _, err := r.st.Migrate(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
