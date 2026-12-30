package sqlstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// account makes an account, with an address unless email is empty.
func account(t *testing.T, s *Store, name, email string) int64 {
	t.Helper()
	ctx := context.Background()
	u, err := s.CreateUser(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	if email != "" {
		setEmail(t, s, u.ID, name, email)
	}
	return u.ID
}

func setEmail(t *testing.T, s *Store, id int64, name, email string) {
	t.Helper()
	if err := s.UpdateUserProfile(context.Background(), id, name, "", "", email, nil); err != nil {
		t.Fatal(err)
	}
}

func profileOf(t *testing.T, s *Store, owner int64) int64 {
	t.Helper()
	ctx := context.Background()
	h, err := s.CreateHousehold(ctx, models.Household{Name: "Home", CreatedBy: owner}, owner)
	if err != nil {
		t.Fatal(err)
	}
	kid, err := s.CreateProfile(ctx, owner, store.Profile{HouseholdID: h.ID, Name: "Kid", Timezone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	return kid.ID
}

func newShare(owner int64, email string) models.Share {
	return models.Share{OwnerID: owner, Email: email, Metrics: []string{"weight_kg"}, ExpiresAt: time.Now().Add(time.Hour)}
}

func mustShare(t *testing.T, s *Store, owner int64, email, token string) models.Share {
	t.Helper()
	sh, err := s.CreateShare(context.Background(), newShare(owner, email), token)
	if err != nil {
		t.Fatalf("create share with %s: %v", email, err)
	}
	return sh
}

// setShare changes columns of a share behind the store's back, to move it through time.
func setShare(t *testing.T, s *Store, id int64, column string, value any) {
	t.Helper()
	if err := s.ExecForTests(context.Background(), "UPDATE data_shares SET "+column+" = ? WHERE id = ?", value, id); err != nil {
		t.Fatal(err)
	}
}

func ago(d time.Duration) time.Time { return time.Now().UTC().Add(-d) }

func shareIDs(t *testing.T, list []models.Share, err error) []int64 {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	ids := []int64{}
	for _, sh := range list {
		ids = append(ids, sh.ID)
	}
	slices.Sort(ids)
	return ids
}

func received(t *testing.T, s *Store, user int64) []int64 {
	t.Helper()
	list, err := s.ListReceivedShares(context.Background(), user)
	return shareIDs(t, list, err)
}

func wantErr(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("%s: %v, want %v", what, err, want)
	}
}

func TestCreateShareStoresAPendingShare(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "owner@example.com")
	since := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	ends := time.Now().Add(48 * time.Hour).In(time.FixedZone("x", 3600)).Truncate(time.Second)
	sh := newShare(owner, "  Friend@Example.COM ")
	sh.Metrics, sh.Since, sh.EndsAt = []string{"ecg", "weight_kg", "ecg"}, &since, &ends
	made, err := s.CreateShare(ctx, sh, "tok")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetShare(ctx, owner, made.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []models.Share{made, got} {
		if m.ID == 0 || m.OwnerID != owner || m.RecipientID != 0 || m.Email != "friend@example.com" || m.State != models.SharePending ||
			!slices.Equal(m.Metrics, []string{"weight_kg", "ecg"}) || !m.Since.Equal(since) || !m.EndsAt.Equal(ends) || m.EndsAt.Location() != time.UTC ||
			m.CreatedAt.IsZero() || !m.ExpiresAt.After(m.CreatedAt) || m.AnsweredAt != nil || m.ViewedAt != nil {
			t.Errorf("share: %+v", m)
		}
	}
}

func TestCreateShareRefuses(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "owner@example.com")
	kid := profileOf(t, s, owner)
	for name, c := range map[string]struct {
		change func(*models.Share)
		want   error
	}{
		"an unknown metric": {func(sh *models.Share) { sh.Metrics = []string{"weight_kg", "notes"} }, store.ErrInvalid},
		"no metric":         {func(sh *models.Share) { sh.Metrics = nil }, store.ErrInvalid},
		"no address":        {func(sh *models.Share) { sh.Email = "   " }, store.ErrInvalid},
		"a profile":         {func(sh *models.Share) { sh.OwnerID = kid }, store.ErrNotFound},
		"an unknown owner":  {func(sh *models.Share) { sh.OwnerID = 987654 }, store.ErrNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			sh := newShare(owner, "friend@example.com")
			c.change(&sh)
			_, err := s.CreateShare(ctx, sh, "tok-"+name)
			wantErr(t, "create", err, c.want)
		})
	}
	if n := rawColumn(t, s, "SELECT CAST(COUNT(*) AS TEXT) FROM data_shares"); n != "0" {
		t.Errorf("%s shares were stored", n)
	}
}

func TestOneShareForAnAddressUntilItIsOver(t *testing.T) {
	ctx := context.Background()
	const day = 24 * time.Hour
	for name, c := range map[string]struct {
		state    string
		column   string
		value    time.Time
		replaced bool
	}{
		"a pending one":                    {models.SharePending, "", time.Time{}, false},
		"an expired one":                   {models.SharePending, "expires_at", ago(time.Minute), true},
		"an active one":                    {models.ShareActive, "", time.Time{}, false},
		"an active one before its end":     {models.ShareActive, "ends_at", ago(-time.Hour), false},
		"an active one after its end date": {models.ShareActive, "ends_at", ago(time.Minute), true},
		"a freshly declined one":           {models.ShareDeclined, "", time.Time{}, false},
		"one declined 29 days ago":         {models.ShareDeclined, "answered_at", ago(29 * day), false},
		"one declined 31 days ago":         {models.ShareDeclined, "answered_at", ago(31 * day), true},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			owner := account(t, s, "owner", "owner@example.com")
			friend := account(t, s, "friend", "friend@example.com")
			other := account(t, s, "other", "other@example.com")
			old := mustShare(t, s, owner, "friend@example.com", "old")
			switch c.state {
			case models.ShareActive:
				if err := s.AcceptShare(ctx, friend, old.ID, false); err != nil {
					t.Fatal(err)
				}
			case models.ShareDeclined:
				if err := s.DeclineShare(ctx, friend, old.ID); err != nil {
					t.Fatal(err)
				}
			}
			if c.column != "" {
				setShare(t, s, old.ID, c.column, c.value)
			}
			// Another owner's share with the same address is never in the way, and is not replaced.
			theirs := mustShare(t, s, other, "friend@example.com", "theirs")

			fresh, err := s.CreateShare(ctx, newShare(owner, "FRIEND@example.com"), "new")
			list, lerr := s.ListShares(ctx, owner)
			ids := shareIDs(t, list, lerr)
			if c.replaced {
				if err != nil || !slices.Equal(ids, []int64{fresh.ID}) {
					t.Fatalf("not replaced: %v %v", err, ids)
				}
			} else if !errors.Is(err, store.ErrExists) || !slices.Equal(ids, []int64{old.ID}) {
				t.Fatalf("want ErrExists, got %v %v", err, ids)
			}
			if _, err := s.GetShare(ctx, other, theirs.ID); err != nil {
				t.Errorf("the other owner's share: %v", err)
			}
		})
	}
}

// concurrentStore is a store that several writers can use at once.
func concurrentStore(t *testing.T) *Store {
	if os.Getenv("DEXAFIX_TEST_POSTGRES_DSN") != "" {
		return newStore(t)
	}
	return openFile(t, filepath.Join(t.TempDir(), "c.db"))
}

func TestAnOwnerHasAtMostMaxPendingShares(t *testing.T) {
	ctx := context.Background()
	s := concurrentStore(t)
	owner := account(t, s, "owner", "")
	other := account(t, s, "other", "")
	var wg sync.WaitGroup
	errs := make([]error, store.MaxPendingShares+8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.CreateShare(ctx, newShare(owner, fmt.Sprintf("f%d@example.com", i)), fmt.Sprintf("tok%d", i))
		}()
	}
	wg.Wait()
	made := 0
	for _, err := range errs {
		if err == nil {
			made++
		} else if !errors.Is(err, store.ErrTooManyInvites) {
			t.Errorf("create: %v", err)
		}
	}
	list, err := s.ListShares(ctx, owner)
	if err != nil || made != store.MaxPendingShares || len(list) != store.MaxPendingShares {
		t.Fatalf("made %d, stored %d, want %d: %v", made, len(list), store.MaxPendingShares, err)
	}
	mustShare(t, s, other, "f0@example.com", "other") // the limit is per owner
	_, err = s.CreateShare(ctx, newShare(owner, "one.more@example.com"), "more")
	wantErr(t, "over the limit", err, store.ErrTooManyInvites)

	// Answered and expired ones no longer count.
	setShare(t, s, list[0].ID, "expires_at", ago(time.Minute))
	mustShare(t, s, owner, "one.more@example.com", "more")
	if err := s.DeclineShareByToken(ctx, rawColumn(t, s, fmt.Sprintf("SELECT token_hash FROM data_shares WHERE id = %d", list[1].ID))); err != nil {
		t.Fatal(err)
	}
	mustShare(t, s, owner, "two.more@example.com", "more2")
}

func TestTheAddressOfAShareIsSealed(t *testing.T) {
	ctx := context.Background()
	s := openFile(t, filepath.Join(t.TempDir(), "a.db"), WithCipher(testCipher(t, 1)))
	owner := account(t, s, "owner", "")
	sh := mustShare(t, s, owner, "friend@example.com", "tok")
	email := rawColumn(t, s, "SELECT recipient_email FROM data_shares")
	lookup := rawColumn(t, s, "SELECT recipient_lookup FROM data_shares")
	if !strings.HasPrefix(email, encV2) || strings.Contains(email, "friend") || lookup != *s.emailLookup("friend@example.com") {
		t.Fatalf("stored %q %q", email, lookup)
	}
	if got, err := s.GetShare(ctx, owner, sh.ID); err != nil || got.Email != "friend@example.com" || sh.Email != got.Email {
		t.Fatalf("read back: %+v %v", got, err)
	}
}

func TestOnlyTheOwnerReadsAndChangesAShare(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "")
	other := account(t, s, "other", "")
	sh := mustShare(t, s, owner, "friend@example.com", "tok")

	_, err := s.GetShare(ctx, other, sh.ID)
	wantErr(t, "get", err, store.ErrNotFound)
	wantErr(t, "update", s.UpdateShare(ctx, other, sh.ID, []string{"bmi"}, nil, nil), store.ErrNotFound)
	wantErr(t, "renew", s.RenewShare(ctx, other, sh.ID, "stolen", time.Now().Add(time.Hour)), store.ErrNotFound)
	wantErr(t, "delete", s.DeleteShare(ctx, other, sh.ID), store.ErrNotFound)
	if list, err := s.ListShares(ctx, other); err != nil || len(list) != 0 {
		t.Errorf("the other's list: %+v %v", list, err)
	}
	if got, err := s.ShareByToken(ctx, "tok"); err != nil || !slices.Equal(got.Metrics, []string{"weight_kg"}) {
		t.Fatalf("the share was changed: %+v %v", got, err)
	}

	since, ends := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), time.Now().Add(time.Hour).Truncate(time.Second).UTC()
	if err := s.UpdateShare(ctx, owner, sh.ID, []string{"bmi", "weight_kg"}, &since, &ends); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetShare(ctx, owner, sh.ID)
	if !slices.Equal(got.Metrics, []string{"weight_kg", "bmi"}) || !got.Since.Equal(since) || !got.EndsAt.Equal(ends) || got.State != models.SharePending {
		t.Fatalf("updated: %+v", got)
	}
	wantErr(t, "update with an unknown metric", s.UpdateShare(ctx, owner, sh.ID, []string{"x"}, nil, nil), store.ErrInvalid)
	wantErr(t, "update with no metric", s.UpdateShare(ctx, owner, sh.ID, nil, nil, nil), store.ErrInvalid)
	if err := s.UpdateShare(ctx, owner, sh.ID, []string{"bmi"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetShare(ctx, owner, sh.ID); got.Since != nil || got.EndsAt != nil || !slices.Equal(got.Metrics, []string{"bmi"}) {
		t.Fatalf("cleared: %+v", got)
	}
	if err := s.DeleteShare(ctx, owner, sh.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.GetShare(ctx, owner, sh.ID)
	wantErr(t, "get after delete", err, store.ErrNotFound)
	wantErr(t, "delete twice", s.DeleteShare(ctx, owner, sh.ID), store.ErrNotFound)
}

func TestAnActiveShareCanBeChangedAndRevokedButNotRenewed(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "")
	friend := account(t, s, "friend", "friend@example.com")
	sh := mustShare(t, s, owner, "friend@example.com", "tok")
	if err := s.AcceptShare(ctx, friend, sh.ID, false); err != nil {
		t.Fatal(err)
	}
	wantErr(t, "renew", s.RenewShare(ctx, owner, sh.ID, "again", time.Now().Add(time.Hour)), store.ErrNotFound)
	if err := s.UpdateShare(ctx, owner, sh.ID, []string{"bmi"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetReceivedShare(ctx, friend, sh.ID); err != nil || !got.Has("bmi") || got.Has("weight_kg") {
		t.Fatalf("recipient sees: %+v %v", got, err)
	}
	if err := s.DeleteShare(ctx, owner, sh.ID); err != nil {
		t.Fatal(err)
	}
	_, err := s.GetReceivedShare(ctx, friend, sh.ID)
	wantErr(t, "after revoking", err, store.ErrNotFound)
}

func TestADeclinedShareStaysForItsCooldown(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "")
	sh := mustShare(t, s, owner, "friend@example.com", "tok")
	if err := s.DeclineShareByToken(ctx, "tok"); err != nil {
		t.Fatal(err)
	}
	wantErr(t, "update", s.UpdateShare(ctx, owner, sh.ID, []string{"bmi"}, nil, nil), store.ErrNotFound)
	wantErr(t, "delete", s.DeleteShare(ctx, owner, sh.ID), store.ErrNotFound)
	wantErr(t, "renew", s.RenewShare(ctx, owner, sh.ID, "again", time.Now().Add(time.Hour)), store.ErrNotFound)
	list, err := s.ListShares(ctx, owner)
	if err != nil || len(list) != 1 || list[0].State != models.ShareDeclined || list[0].AnsweredAt == nil || list[0].RecipientID != 0 || !list[0].Has("weight_kg") {
		t.Fatalf("list: %+v %v", list, err)
	}
}

func TestSharesAreListedNewestFirst(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "")
	a := mustShare(t, s, owner, "a@example.com", "a")
	b := mustShare(t, s, owner, "b@example.com", "b")
	setShare(t, s, a.ID, "created_at", ago(time.Hour))
	setShare(t, s, b.ID, "created_at", ago(2*time.Hour))
	setShare(t, s, b.ID, "expires_at", ago(time.Hour)) // an expired one is still listed
	list, err := s.ListShares(ctx, owner)
	if err != nil || len(list) != 2 || list[0].ID != a.ID || list[1].ID != b.ID {
		t.Fatalf("%+v %v", list, err)
	}
}

func TestAShareWaitsForTheAccountWithItsAddress(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "owner@example.com")
	other := account(t, s, "other", "other@example.com")
	nobody := account(t, s, "nobody", "")
	kid := profileOf(t, s, owner)
	sh := mustShare(t, s, owner, "friend@example.com", "tok")
	friend := account(t, s, "friend", "Friend@Example.com") // joins afterwards

	if got := received(t, s, friend); !slices.Equal(got, []int64{sh.ID}) {
		t.Fatalf("received: %v", got)
	}
	for name, id := range map[string]int64{"another address": other, "no address": nobody, "a profile": kid, "the owner": owner, "an unknown user": 987654} {
		if got := received(t, s, id); len(got) != 0 {
			t.Errorf("%s received %v", name, got)
		}
		wantErr(t, name+" accepts", s.AcceptShare(ctx, id, sh.ID, false), store.ErrNotFound)
		wantErr(t, name+" declines", s.DeclineShare(ctx, id, sh.ID), store.ErrNotFound)
	}
	// Pending is not readable yet.
	_, err := s.GetReceivedShare(ctx, friend, sh.ID)
	wantErr(t, "read while pending", err, store.ErrNotFound)

	setShare(t, s, sh.ID, "ends_at", ago(time.Minute))
	wantErr(t, "accept after the end date", s.AcceptShare(ctx, friend, sh.ID, false), store.ErrNotFound)
	setShare(t, s, sh.ID, "ends_at", nil)
	setShare(t, s, sh.ID, "expires_at", ago(time.Minute))
	if got := received(t, s, friend); len(got) != 0 {
		t.Errorf("an expired share is offered: %v", got)
	}
	wantErr(t, "accept when expired", s.AcceptShare(ctx, friend, sh.ID, false), store.ErrNotFound)
	wantErr(t, "decline when expired", s.DeclineShare(ctx, friend, sh.ID), store.ErrNotFound)
}

func TestNobodyAcceptsTheirOwnShare(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "owner@example.com")
	sh := mustShare(t, s, owner, "owner@example.com", "tok")
	wantErr(t, "accept", s.AcceptShare(ctx, owner, sh.ID, false), store.ErrNotFound)
}

func TestAcceptingWithVerificationNeedsAProvenAddress(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "owner@example.com")
	friend := account(t, s, "friend", "friend@example.com")
	sh := mustShare(t, s, owner, "friend@example.com", "tok")
	// Somebody else's proven address does not count.
	if err := s.SetEmailVerified(ctx, owner, "owner@example.com"); err != nil {
		t.Fatal(err)
	}
	wantErr(t, "unproven", s.AcceptShare(ctx, friend, sh.ID, true), store.ErrNotFound)
	if err := s.SetEmailVerified(ctx, friend, "friend@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := s.AcceptShare(ctx, friend, sh.ID, true); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetReceivedShare(ctx, friend, sh.ID)
	if err != nil || got.State != models.ShareActive || got.RecipientID != friend || got.AnsweredAt == nil {
		t.Fatalf("accepted: %+v %v", got, err)
	}
	wantErr(t, "accept twice", s.AcceptShare(ctx, friend, sh.ID, true), store.ErrNotFound)
	wantErr(t, "decline after accepting", s.DeclineShare(ctx, friend, sh.ID), store.ErrNotFound)
	_, err = s.ShareByToken(ctx, "tok")
	wantErr(t, "the link after accepting", err, store.ErrNotFound)
	wantErr(t, "declining by the link after accepting", s.DeclineShareByToken(ctx, "tok"), store.ErrNotFound)
}

func TestOneOfSeveralAcceptsAtOnceWins(t *testing.T) {
	ctx := context.Background()
	s := concurrentStore(t)
	owner := account(t, s, "owner", "")
	friend := account(t, s, "friend", "friend@example.com")
	sh := mustShare(t, s, owner, "friend@example.com", "tok")
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = s.AcceptShare(ctx, friend, sh.ID, false)
		}()
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		if err == nil {
			won++
		} else if !errors.Is(err, store.ErrNotFound) {
			t.Errorf("accept: %v", err)
		}
	}
	if won != 1 {
		t.Fatalf("%d winners", won)
	}
}

func TestAChangeOfAddressKeepsAnAcceptedShareAndLosesAPendingOne(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "")
	second := account(t, s, "second", "")
	friend := account(t, s, "friend", "friend@example.com")
	accepted := mustShare(t, s, owner, "friend@example.com", "a")
	pending := mustShare(t, s, second, "friend@example.com", "b")
	if err := s.AcceptShare(ctx, friend, accepted.ID, false); err != nil {
		t.Fatal(err)
	}
	setEmail(t, s, friend, "friend", "moved@example.com")
	if got := received(t, s, friend); !slices.Equal(got, []int64{accepted.ID}) {
		t.Fatalf("received: %v", got)
	}
	wantErr(t, "accept the old address's share", s.AcceptShare(ctx, friend, pending.ID, false), store.ErrNotFound)
}

func TestTheLinkOfAShare(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "")
	sh := mustShare(t, s, owner, "friend@example.com", "first")
	if got, err := s.ShareByToken(ctx, "first"); err != nil || got.ID != sh.ID || got.Email != "friend@example.com" {
		t.Fatalf("by token: %+v %v", got, err)
	}
	_, err := s.ShareByToken(ctx, "unknown")
	wantErr(t, "unknown link", err, store.ErrNotFound)
	wantErr(t, "declining by an unknown link", s.DeclineShareByToken(ctx, "unknown"), store.ErrNotFound)

	// An expired link is dead; renewing gives a new one and leaves the old one dead.
	setShare(t, s, sh.ID, "expires_at", ago(time.Minute))
	_, err = s.ShareByToken(ctx, "first")
	wantErr(t, "expired link", err, store.ErrNotFound)
	wantErr(t, "declining by an expired link", s.DeclineShareByToken(ctx, "first"), store.ErrNotFound)
	expires := time.Now().Add(24 * time.Hour).Truncate(time.Second)
	if err := s.RenewShare(ctx, owner, sh.ID, "second", expires); err != nil {
		t.Fatal(err)
	}
	_, err = s.ShareByToken(ctx, "first")
	wantErr(t, "the replaced link", err, store.ErrNotFound)
	if got, err := s.ShareByToken(ctx, "second"); err != nil || !got.ExpiresAt.Equal(expires) {
		t.Fatalf("renewed: %+v %v", got, err)
	}
	if err := s.DeclineShareByToken(ctx, "second"); err != nil {
		t.Fatal(err)
	}
	_, err = s.ShareByToken(ctx, "second")
	wantErr(t, "the answered link", err, store.ErrNotFound)
	wantErr(t, "declining twice", s.DeclineShareByToken(ctx, "second"), store.ErrNotFound)
}

func TestLeavingAndViewingAShare(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "")
	friend := account(t, s, "friend", "friend@example.com")
	other := account(t, s, "other", "other@example.com")
	sh := mustShare(t, s, owner, "friend@example.com", "tok")
	wantErr(t, "leave while pending", s.LeaveShare(ctx, friend, sh.ID), store.ErrNotFound)
	if err := s.AcceptShare(ctx, friend, sh.ID, false); err != nil {
		t.Fatal(err)
	}
	_, err := s.GetReceivedShare(ctx, other, sh.ID)
	wantErr(t, "another user reads", err, store.ErrNotFound)
	_, err = s.GetReceivedShare(ctx, owner, sh.ID)
	wantErr(t, "the owner reads as recipient", err, store.ErrNotFound)
	wantErr(t, "another user leaves", s.LeaveShare(ctx, other, sh.ID), store.ErrNotFound)

	if err := s.MarkShareViewed(ctx, sh.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetShare(ctx, owner, sh.ID); got.ViewedAt == nil || time.Since(*got.ViewedAt) > time.Minute {
		t.Fatalf("viewed: %+v", got)
	}

	// An end date in the future keeps it readable, one in the past does not.
	setShare(t, s, sh.ID, "ends_at", ago(-time.Hour))
	if _, err := s.GetReceivedShare(ctx, friend, sh.ID); err != nil || !slices.Equal(received(t, s, friend), []int64{sh.ID}) {
		t.Fatalf("before the end date: %v", err)
	}
	setShare(t, s, sh.ID, "ends_at", ago(time.Minute))
	_, err = s.GetReceivedShare(ctx, friend, sh.ID)
	wantErr(t, "read after the end date", err, store.ErrNotFound)
	if got := received(t, s, friend); len(got) != 0 {
		t.Errorf("an ended share is listed: %v", got)
	}

	if err := s.LeaveShare(ctx, friend, sh.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.GetShare(ctx, owner, sh.ID)
	wantErr(t, "after leaving", err, store.ErrNotFound)
}

func TestPurgeSharesDeletesWhatWasOverBeforeTheCutoff(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "")
	friend := account(t, s, "friend", "friend@example.com")
	cutoff := ago(24 * time.Hour)
	old, young := ago(48*time.Hour), ago(time.Hour)
	var gone, kept []int64
	n := 0
	add := func(state, column string, value time.Time, purgedToo bool) {
		t.Helper()
		n++
		// Each share is another owner's, so that one recipient can have an active one of each.
		from := account(t, s, fmt.Sprintf("o%d", n), "")
		sh := mustShare(t, s, from, "friend@example.com", fmt.Sprint(n))
		switch state {
		case models.ShareActive:
			if err := s.AcceptShare(ctx, friend, sh.ID, false); err != nil {
				t.Fatal(err)
			}
		case models.ShareDeclined:
			if err := s.DeclineShare(ctx, friend, sh.ID); err != nil {
				t.Fatal(err)
			}
		}
		if column != "" {
			setShare(t, s, sh.ID, column, value)
		}
		if purgedToo {
			gone = append(gone, sh.ID)
		} else {
			kept = append(kept, sh.ID)
		}
	}
	add(models.SharePending, "expires_at", old, true)
	add(models.SharePending, "expires_at", young, false)
	add(models.SharePending, "", time.Time{}, false)
	add(models.ShareActive, "ends_at", old, true)
	add(models.ShareActive, "ends_at", young, false)
	add(models.ShareActive, "", time.Time{}, false)
	add(models.ShareActive, "expires_at", old, false) // the expiry of an invitation says nothing once accepted
	add(models.ShareDeclined, "answered_at", old, true)
	add(models.ShareDeclined, "answered_at", young, false)
	mine := mustShare(t, s, owner, "x@example.com", "mine")
	kept = append(kept, mine.ID)

	purged, err := s.PurgeShares(ctx, cutoff)
	if err != nil || purged != int64(len(gone)) {
		t.Fatalf("purged %d %v, want %d", purged, err, len(gone))
	}
	var left []int64
	if err := s.db.NewRaw("SELECT id FROM data_shares").Scan(ctx, &left); err != nil {
		t.Fatal(err)
	}
	slices.Sort(left)
	slices.Sort(kept)
	if !slices.Equal(left, kept) {
		t.Fatalf("left %v, want %v", left, kept)
	}
}

func TestDeletingAnAccountRemovesItsShares(t *testing.T) {
	ctx := context.Background()
	for _, who := range []string{"owner", "recipient"} {
		t.Run(who, func(t *testing.T) {
			s := newStore(t)
			account(t, s, "admin", "")
			owner := account(t, s, "owner", "owner@example.com")
			friend := account(t, s, "friend", "friend@example.com")
			sh := mustShare(t, s, owner, "friend@example.com", "tok")
			if err := s.AcceptShare(ctx, friend, sh.ID, false); err != nil {
				t.Fatal(err)
			}
			if err := s.CreateEmailVerification(ctx, "v", friend, emailOf(t, s, friend), time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			id := owner
			if who == "recipient" {
				id = friend
			}
			if err := s.DeleteUser(ctx, id); err != nil {
				t.Fatal(err)
			}
			if n := rawColumn(t, s, "SELECT CAST(COUNT(*) AS TEXT) FROM data_shares"); n != "0" {
				t.Errorf("%s shares left", n)
			}
			want := "1"
			if who == "recipient" {
				want = "0"
			}
			if n := rawColumn(t, s, "SELECT CAST(COUNT(*) AS TEXT) FROM email_verifications"); n != want {
				t.Errorf("%s verification links left", n)
			}
		})
	}
}

// ---- proof that an address is somebody's ----

func verifiedAt(t *testing.T, s *Store, id int64) *time.Time {
	t.Helper()
	u, err := s.GetUser(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return u.EmailVerifiedAt
}

func TestAVerificationLinkProvesTheAddressOnce(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "owner@example.com")
	other := account(t, s, "other", "other@example.com")
	for tok, id := range map[string]int64{"one": owner, "two": owner, "theirs": other} {
		if err := s.CreateEmailVerification(ctx, tok, id, emailOf(t, s, id), time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if verifiedAt(t, s, owner) != nil {
		t.Fatal("verified before the link was used")
	}
	_, err := s.ConfirmEmail(ctx, "unknown")
	wantErr(t, "unknown link", err, store.ErrNotFound)
	u, err := s.ConfirmEmail(ctx, "one")
	if err != nil || u.ID != owner || u.Email != "owner@example.com" || u.EmailVerifiedAt == nil {
		t.Fatalf("confirm: %+v %v", u, err)
	}
	if verifiedAt(t, s, owner) == nil || verifiedAt(t, s, other) != nil {
		t.Fatal("the wrong account is verified")
	}
	for _, tok := range []string{"one", "two"} { // used, and the other one of the same user
		_, err = s.ConfirmEmail(ctx, tok)
		wantErr(t, "link "+tok+" again", err, store.ErrNotFound)
	}
	if _, err := s.ConfirmEmail(ctx, "theirs"); err != nil {
		t.Errorf("another user's link: %v", err)
	}
}

func TestOneOfSeveralConfirmsAtOnceWins(t *testing.T) {
	ctx := context.Background()
	s := concurrentStore(t)
	id := account(t, s, "owner", "owner@example.com")
	if err := s.CreateEmailVerification(ctx, "v", id, emailOf(t, s, id), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.ConfirmEmail(ctx, "v")
		}()
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		if err == nil {
			won++
		}
	}
	if won != 1 {
		t.Fatalf("%d winners: %v", won, errs)
	}
}

func TestVerificationLinksAreRefused(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "owner@example.com")
	kid := profileOf(t, s, owner)
	wantErr(t, "for a profile", s.CreateEmailVerification(ctx, "p", kid, "friend@example.com", time.Now().Add(time.Hour)), store.ErrNotFound)
	wantErr(t, "for an unknown user", s.CreateEmailVerification(ctx, "u", 987654, "friend@example.com", time.Now().Add(time.Hour)), store.ErrNotFound)
	if err := s.CreateEmailVerification(ctx, "old", owner, emailOf(t, s, owner), ago(time.Minute)); err != nil {
		t.Fatal(err)
	}
	_, err := s.ConfirmEmail(ctx, "old")
	wantErr(t, "expired", err, store.ErrNotFound)
	if verifiedAt(t, s, owner) != nil {
		t.Fatal("an expired link verified")
	}
}

func TestChangingTheAddressUnverifiesIt(t *testing.T) {
	ctx := context.Background()
	for name, to := range map[string]string{"another address": "new@example.com", "no address": ""} {
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			id := account(t, s, "owner", "owner@example.com")
			other := account(t, s, "other", "other@example.com")
			for tok, u := range map[string]int64{"v": id, "theirs": other} {
				if err := s.CreateEmailVerification(ctx, tok, u, emailOf(t, s, u), time.Now().Add(time.Hour)); err != nil {
					t.Fatal(err)
				}
			}
			for u, email := range map[int64]string{id: "owner@example.com", other: "other@example.com"} {
				if err := s.SetEmailVerified(ctx, u, email); err != nil {
					t.Fatal(err)
				}
			}
			setEmail(t, s, id, "owner", to)
			if verifiedAt(t, s, id) != nil {
				t.Error("still verified")
			}
			_, err := s.ConfirmEmail(ctx, "v")
			wantErr(t, "the old link", err, store.ErrNotFound)
			if verifiedAt(t, s, other) == nil {
				t.Error("the other account lost its proof")
			}
			if _, err := s.ConfirmEmail(ctx, "theirs"); err != nil {
				t.Errorf("the other account lost its link: %v", err)
			}
		})
	}
}

func TestSavingTheProfileWithTheSameAddressKeepsTheProofAndTheLink(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	id := account(t, s, "owner", "owner@example.com")
	account(t, s, "other", "other@example.com")
	if err := s.SetEmailVerified(ctx, id, "owner@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateEmailVerification(ctx, "v", id, emailOf(t, s, id), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	before := *verifiedAt(t, s, id)
	setEmail(t, s, id, "renamed", " OWNER@example.com")
	if v := verifiedAt(t, s, id); v == nil || !v.Equal(before) {
		t.Fatalf("proof: %v, was %v", v, before)
	}
	// A refused change keeps both too.
	err := s.UpdateUserProfile(ctx, id, "renamed", "", "", "other@example.com", nil)
	if err == nil {
		t.Fatal("a taken address was accepted")
	}
	if verifiedAt(t, s, id) == nil {
		t.Error("a refused change removed the proof")
	}
	if _, err := s.ConfirmEmail(ctx, "v"); err != nil {
		t.Errorf("link: %v", err)
	}
}

func TestSetEmailVerifiedOnlyForTheCurrentAddress(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	id := account(t, s, "owner", "owner@example.com")
	nobody := account(t, s, "nobody", "")
	wantErr(t, "a stale address", s.SetEmailVerified(ctx, id, "old@example.com"), store.ErrNotFound)
	wantErr(t, "an empty address", s.SetEmailVerified(ctx, id, " "), store.ErrNotFound)
	wantErr(t, "no address on the account", s.SetEmailVerified(ctx, nobody, ""), store.ErrNotFound)
	wantErr(t, "an unknown user", s.SetEmailVerified(ctx, 987654, "owner@example.com"), store.ErrNotFound)
	if verifiedAt(t, s, id) != nil {
		t.Fatal("verified")
	}
	if err := s.SetEmailVerified(ctx, id, " Owner@Example.com "); err != nil {
		t.Fatal(err)
	}
	first := *verifiedAt(t, s, id)
	if err := s.SetEmailVerified(ctx, id, "owner@example.com"); err != nil || !verifiedAt(t, s, id).Equal(first) {
		t.Fatalf("the first proof moved: %v", err)
	}
}

func TestPurgeEmailVerifications(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	id := account(t, s, "owner", "owner@example.com")
	for tok, exp := range map[string]time.Time{"old": ago(48 * time.Hour), "young": ago(time.Hour), "live": ago(-time.Hour)} {
		if err := s.CreateEmailVerification(ctx, tok, id, emailOf(t, s, id), exp); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := s.PurgeEmailVerifications(ctx, ago(24*time.Hour)); err != nil || n != 1 {
		t.Fatalf("purged %d %v", n, err)
	}
	if _, err := s.ConfirmEmail(ctx, "live"); err != nil {
		t.Fatal(err)
	}
}

// ---- keys ----

// sharedStore is a store in a file with one pending share of owner with friend@example.com.
func sharedStore(t *testing.T, path string, opts ...Option) (s *Store, owner, id int64) {
	t.Helper()
	s = openFile(t, path, opts...)
	owner = account(t, s, "owner", "")
	return s, owner, mustShare(t, s, owner, "friend@example.com", "tok").ID
}

const (
	rawShareEmail  = "SELECT recipient_email FROM data_shares"
	rawShareLookup = "SELECT recipient_lookup FROM data_shares"
)

func TestRekeyMovesTheAddressOfAShareAndItsLookup(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "a.db")
	s, owner, id := sharedStore(t, path, WithCipher(cipherWith(t, 1)))
	s.Close()

	s = openFile(t, path, WithCipher(cipherWith(t, 1)))
	// Rekey with the key the data has changes nothing.
	if st, err := s.Rekey(ctx, false); err != nil || st.Emails != 0 || st.Lookups != 0 {
		t.Fatalf("same key: %+v %v", st, err)
	}
	old := rawColumn(t, s, rawShareEmail)
	oldLookup := rawColumn(t, s, rawShareLookup)
	s.cipher = cipherWith(t, 2, 1) // without opening again, which would already move the lookup
	s.BodyStore.cipher = s.cipher.bodyCipher()

	dry, err := s.Rekey(ctx, true)
	if err != nil || dry.Emails != 1 || dry.Lookups != 1 {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if rawColumn(t, s, rawShareEmail) != old || rawColumn(t, s, rawShareLookup) != oldLookup {
		t.Fatal("the dry run changed the share")
	}
	done, err := s.Rekey(ctx, false)
	if err != nil || done.Emails != 1 || done.Lookups != 1 {
		t.Fatalf("rekey: %+v %v", done, err)
	}
	if again, err := s.Rekey(ctx, false); err != nil || again.Changed() != 0 {
		t.Fatalf("second run: %+v %v", again, err)
	}
	s.Close()

	s = openFile(t, path, WithCipher(cipherWith(t, 2)))
	friend := account(t, s, "friend", "friend@example.com")
	if got := received(t, s, friend); !slices.Equal(got, []int64{id}) {
		t.Fatalf("received with the new key: %v", got)
	}
	if got, err := s.GetShare(ctx, owner, id); err != nil || got.Email != "friend@example.com" {
		t.Fatalf("address with the new key: %+v %v", got, err)
	}
}

func TestRekeyRepairsALookupAlone(t *testing.T) {
	ctx := context.Background()
	s, _, id := sharedStore(t, filepath.Join(t.TempDir(), "a.db"), WithCipher(cipherWith(t, 1)))
	want := rawColumn(t, s, rawShareLookup)
	sealed := rawColumn(t, s, rawShareEmail)
	setShare(t, s, id, "recipient_lookup", "stale")
	st, err := s.Rekey(ctx, false)
	if err != nil || st.Emails != 0 || st.Lookups != 1 || rawColumn(t, s, rawShareLookup) != want || rawColumn(t, s, rawShareEmail) != sealed {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestAShareWrittenWithoutAKeyIsSealedWhenTheStoreGetsOne(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "a.db")
	s, owner, id := sharedStore(t, path)
	if v := rawColumn(t, s, rawShareEmail); v != "friend@example.com" {
		t.Fatalf("stored %q", v)
	}
	s.Close()
	s = openFile(t, path, WithCipher(cipherWith(t, 1)))
	if v := rawColumn(t, s, rawShareEmail); !strings.HasPrefix(v, encV2) {
		t.Fatalf("left as %q", v)
	}
	friend := account(t, s, "friend", "friend@example.com")
	if got := received(t, s, friend); !slices.Equal(got, []int64{id}) {
		t.Fatalf("received: %v", got)
	}
	if got, err := s.GetShare(ctx, owner, id); err != nil || got.Email != "friend@example.com" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestAShareAddressNoKeyOpensIsReported(t *testing.T) {
	ctx := context.Background()
	s, owner, id := sharedStore(t, filepath.Join(t.TempDir(), "a.db"), WithCipher(cipherWith(t, 1)))
	friend := account(t, s, "friend", "friend@example.com")
	setShare(t, s, id, "recipient_email", unknownKeyValue)

	for name, read := range map[string]func() error{
		"get":      func() error { return e1(s.GetShare(ctx, owner, id)) },
		"list":     func() error { return e1(s.ListShares(ctx, owner)) },
		"received": func() error { return e1(s.ListReceivedShares(ctx, friend)) },
		"by link":  func() error { return e1(s.ShareByToken(ctx, "tok")) },
		"startup":  func() error { return s.encryptExisting(ctx) },
	} {
		if err := read(); err == nil {
			t.Errorf("%s did not fail", name)
		}
	}
	for _, dry := range []bool{false, true} {
		if _, err := s.Rekey(ctx, dry); err == nil || !strings.Contains(err.Error(), "e-mail of share") {
			t.Errorf("rekey (dry run %v): %v", dry, err)
		}
	}
}

func TestConfirmingReportsAnAddressNoKeyOpens(t *testing.T) {
	ctx := context.Background()
	s := openFile(t, filepath.Join(t.TempDir(), "a.db"), WithCipher(cipherWith(t, 1)))
	id := account(t, s, "owner", "owner@example.com")
	if err := s.CreateEmailVerification(ctx, "v", id, emailOf(t, s, id), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.ExecForTests(ctx, "UPDATE users SET email = ?", unknownKeyValue); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmEmail(ctx, "v"); err == nil {
		t.Fatal("an unreadable user was returned")
	}
}

// ---- failures and migration ----

type shareFixture struct {
	faultData
	pending, active int64
}

func seedShares(t *testing.T, s *Store) shareFixture {
	t.Helper()
	ctx := context.Background()
	f := shareFixture{faultData: seedFaultData(t, s)}
	f.pending = mustShare(t, s, f.admin, "user@example.com", "pending").ID
	f.active = mustShare(t, s, f.other, "user@example.com", "active").ID
	if err := s.AcceptShare(ctx, f.user, f.active, false); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateEmailVerification(ctx, "v", f.user, "friend@example.com", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestSharesReportADatabaseFailure(t *testing.T) {
	later := func() time.Time { return time.Now().Add(time.Hour) }
	ops := map[string]func(context.Context, *Store, shareFixture) error{
		"CreateShare": func(c context.Context, s *Store, f shareFixture) error {
			return e1(s.CreateShare(c, newShare(f.admin, "new@example.com"), "new"))
		},
		"UpdateShare": func(c context.Context, s *Store, f shareFixture) error {
			return s.UpdateShare(c, f.admin, f.pending, []string{"bmi"}, nil, nil)
		},
		"RenewShare": func(c context.Context, s *Store, f shareFixture) error {
			return s.RenewShare(c, f.admin, f.pending, "again", later())
		},
		"DeleteShare":        func(c context.Context, s *Store, f shareFixture) error { return s.DeleteShare(c, f.admin, f.pending) },
		"GetShare":           func(c context.Context, s *Store, f shareFixture) error { return e1(s.GetShare(c, f.admin, f.pending)) },
		"ListShares":         func(c context.Context, s *Store, f shareFixture) error { return e1(s.ListShares(c, f.admin)) },
		"ListReceivedShares": func(c context.Context, s *Store, f shareFixture) error { return e1(s.ListReceivedShares(c, f.user)) },
		"GetReceivedShare": func(c context.Context, s *Store, f shareFixture) error {
			return e1(s.GetReceivedShare(c, f.user, f.active))
		},
		"ShareByToken": func(c context.Context, s *Store, f shareFixture) error { return e1(s.ShareByToken(c, "pending")) },
		"AcceptShare": func(c context.Context, s *Store, f shareFixture) error {
			return s.AcceptShare(c, f.user, f.pending, false)
		},
		"DeclineShare": func(c context.Context, s *Store, f shareFixture) error { return s.DeclineShare(c, f.user, f.pending) },
		"DeclineShareByToken": func(c context.Context, s *Store, f shareFixture) error {
			return s.DeclineShareByToken(c, "pending")
		},
		"LeaveShare":      func(c context.Context, s *Store, f shareFixture) error { return s.LeaveShare(c, f.user, f.active) },
		"MarkShareViewed": func(c context.Context, s *Store, f shareFixture) error { return s.MarkShareViewed(c, f.active) },
		"PurgeShares":     func(c context.Context, s *Store, f shareFixture) error { return e1(s.PurgeShares(c, later())) },
		"CreateEmailVerification": func(c context.Context, s *Store, f shareFixture) error {
			return s.CreateEmailVerification(c, "w", f.user, "friend@example.com", later())
		},
		"ConfirmEmail": func(c context.Context, s *Store, f shareFixture) error { return e1(s.ConfirmEmail(c, "v")) },
		"SetEmailVerified": func(c context.Context, s *Store, f shareFixture) error {
			return s.SetEmailVerified(c, f.user, "user@example.com")
		},
		"PurgeEmailVerifications": func(c context.Context, s *Store, f shareFixture) error {
			return e1(s.PurgeEmailVerifications(c, later()))
		},
		"Rekey": func(c context.Context, s *Store, f shareFixture) error {
			withKeys(t, s, 1)
			return e1(s.Rekey(c, false))
		},
		"encryptExisting": func(c context.Context, s *Store, f shareFixture) error {
			withKeys(t, s, 1)
			return s.encryptExisting(c)
		},
	}
	for name, op := range ops {
		t.Run(name, func(t *testing.T) {
			if n := failEveryStatement(t, nil, seedShares, op); n == 0 {
				t.Error("no statement was failed")
			}
		})
	}
}

func TestTheSharesMigrationGoesDownAndUpAgain(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "owner@example.com")
	mustShare(t, s, owner, "friend@example.com", "tok")
	if err := s.SetEmailVerified(ctx, owner, "owner@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateTo(ctx, 16); err != nil {
		t.Fatalf("down: %v", err)
	}
	for _, q := range []string{"SELECT id FROM data_shares", "SELECT token_hash FROM email_verifications", "SELECT email_verified_at FROM users"} {
		if _, err := s.db.ExecContext(ctx, q); err == nil {
			t.Errorf("%q still works", q)
		}
	}
	// The database of the version before, with its data, takes the migration.
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	u, err := s.GetUser(ctx, owner)
	if err != nil || u.Email != "owner@example.com" || u.EmailVerifiedAt != nil {
		t.Fatalf("the account after the upgrade: %+v %v", u, err)
	}
	mustShare(t, s, owner, "friend@example.com", "tok")
}

func emailOf(t *testing.T, s *Store, id int64) string {
	t.Helper()
	u, err := s.GetUser(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return u.Email
}

// A link stored after the address changed, by a request that read the old one, proves nothing.
func TestALinkProvesOnlyTheAddressItWasMailedTo(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	id := account(t, s, "owner", "attacker@example.com")
	setEmail(t, s, id, "owner", "victim@example.com")
	if err := s.CreateEmailVerification(ctx, "late", id, "attacker@example.com", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	_, err := s.ConfirmEmail(ctx, "late")
	wantErr(t, "a link for another address", err, store.ErrNotFound)
	if verifiedAt(t, s, id) != nil {
		t.Fatal("the other address was confirmed")
	}
	wantErr(t, "no address", s.CreateEmailVerification(ctx, "none", id, "", time.Now().Add(time.Hour)), store.ErrNotFound)
}

func TestAShareRemembersThatItsLinkMadeAnAccount(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	owner := account(t, s, "owner", "owner@example.com")
	sh, err := s.CreateShare(ctx, models.Share{OwnerID: owner, Email: "new@example.com", Metrics: []string{"bmi"}, ExpiresAt: time.Now().Add(time.Hour)}, "tok")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MarkShareSignedUp(ctx, sh.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ShareByToken(ctx, "tok"); err != nil || got.SignedUpAt == nil {
		t.Fatalf("%+v %v", got, err)
	}
	if err := s.RenewShare(ctx, owner, sh.ID, "tok2", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ShareByToken(ctx, "tok2"); err != nil || got.SignedUpAt != nil {
		t.Fatalf("sending it again should open one account again: %+v %v", got, err)
	}
}
