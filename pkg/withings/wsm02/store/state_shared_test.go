package matstore

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// runStateTests checks the behaviour both implementations of State share. prepare, when not nil,
// makes the devices exist in the registry then (SQL enforces the foreign key of sessions).
func runStateTests(t *testing.T, st State, prepare func(deviceIDs ...int64)) {
	ids := []int64{7, 8}
	if prepare != nil {
		prepare(ids...)
	}

	t.Run("codes", func(t *testing.T) {
		base := t0
		for i := 0; i < MaxCodesPerAddr; i++ {
			if err := st.IssueCode(ctx, "addr1", fmt.Sprintf("a%02d", i), base.Add(time.Duration(i)*10*time.Millisecond)); err != nil {
				t.Fatalf("issue %d: %v", i, err)
			}
		}
		if err := st.IssueCode(ctx, "addr1", "a32", base.Add(400*time.Millisecond)); !errors.Is(err, ErrTooManyCodes) {
			t.Fatalf("per address cap: %v", err)
		}
		if err := st.IssueCode(ctx, "addr2", "a00", base.Add(410*time.Millisecond)); !errors.Is(err, ErrDuplicate) {
			t.Fatalf("duplicate: %v", err)
		}
		if err := st.IssueCode(ctx, "addr2", "b00", base.Add(420*time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		now := base.Add(500 * time.Millisecond)
		got, err := st.LiveCodes(ctx, now)
		if err != nil || len(got) != MaxCodesPerAddr+1 {
			t.Fatalf("live: %d %v", len(got), err)
		}
		if got[0].Code != "b00" || got[0].AddrKey != "addr2" || !got[0].IssuedAt.Equal(base.Add(420*time.Millisecond)) {
			t.Fatalf("newest: %+v", got[0])
		}
		last := got[len(got)-1]
		if last.Code != "a00" || last.AddrKey != "addr1" || !last.IssuedAt.Equal(base) {
			t.Fatalf("oldest: %+v", last)
		}
		if err := st.ConsumeCode(ctx, "a05", now); err != nil {
			t.Fatal(err)
		}
		if err := st.ConsumeCode(ctx, "a05", now); !errors.Is(err, ErrNotFound) {
			t.Fatalf("second use: %v", err)
		}
		if err := st.ConsumeCode(ctx, "zzz", now); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unknown: %v", err)
		}
		later := now.Add(CodeTTL)
		got, err = st.LiveCodes(ctx, later)
		if err != nil || len(got) != 0 {
			t.Fatalf("after expiry: %+v %v", got, err)
		}
		if err := st.ConsumeCode(ctx, "a10", later); !errors.Is(err, ErrNotFound) {
			t.Fatalf("expired code: %v", err)
		}
		if _, err := st.Purge(ctx, later, 100); err != nil {
			t.Fatal(err)
		}
		if err := st.IssueCode(ctx, "addr1", "a00", later); err != nil {
			t.Fatalf("a code after expiry: %v", err)
		}
	})

	t.Run("full pool drops the oldest code of the busiest address", func(t *testing.T) {
		base := t0.Add(24 * time.Hour)
		fillPool(t, st, base)
		now := base.Add(2 * time.Second)
		if err := st.IssueCode(ctx, "late", "newest", now); err != nil {
			t.Fatal(err)
		}
		got, err := st.LiveCodes(ctx, now)
		if err != nil || len(got) != PoolCap || got[0].Code != "newest" {
			t.Fatalf("live: %d %v", len(got), err)
		}
		for _, c := range got {
			if c.Code == "p000000" {
				t.Fatal("the oldest code of the busiest address is still live")
			}
		}
		if err := st.ConsumeCode(ctx, "p000001", now); err != nil {
			t.Fatalf("the next one must stay: %v", err)
		}
	})

	t.Run("sessions", func(t *testing.T) {
		now := t0.Add(48 * time.Hour)
		const device7, device8 = 7, 8
		if err := st.CreateSession(ctx, Session{TokenHash: "expired", DeviceID: device7, ExpiresAt: now}, now); !errors.Is(err, ErrExpired) {
			t.Fatalf("expired session: %v", err)
		}
		exp := now.Add(time.Hour)
		for i := 0; i < MaxSessionsPerDevice; i++ {
			h := fmt.Sprintf("s%d", i)
			if err := st.CreateSession(ctx, Session{TokenHash: h, DeviceID: device7, AddrKey: "a", ExpiresAt: exp}, now.Add(time.Duration(i)*time.Second)); err != nil {
				t.Fatal(err)
			}
		}
		// The ninth session drops the oldest one, and the next drops the one after it.
		if err := st.CreateSession(ctx, Session{TokenHash: "s8", DeviceID: device7, AddrKey: "a", ExpiresAt: exp}, now.Add(8*time.Second)); err != nil {
			t.Fatal(err)
		}
		check := now.Add(9 * time.Second)
		if _, err := st.Session(ctx, "s0", check); !errors.Is(err, ErrNotFound) {
			t.Fatalf("oldest dropped: %v", err)
		}
		got, err := st.Session(ctx, "s1", check)
		if err != nil || got.DeviceID != device7 || got.AddrKey != "a" || got.TokenHash != "s1" ||
			!got.IssuedAt.Equal(now.Add(time.Second)) || !got.ExpiresAt.Equal(exp) {
			t.Fatalf("get: %+v %v", got, err)
		}
		if err := st.CreateSession(ctx, Session{TokenHash: "s9", DeviceID: device7, AddrKey: "a", ExpiresAt: exp}, now.Add(9*time.Second)); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Session(ctx, "s1", check); !errors.Is(err, ErrNotFound) {
			t.Fatalf("second oldest dropped: %v", err)
		}
		if _, err := st.Session(ctx, "s2", check); err != nil {
			t.Fatalf("s2 must stay: %v", err)
		}

		// Another device keeps its sessions.
		if err := st.CreateSession(ctx, Session{TokenHash: "t1", DeviceID: device8, AddrKey: "b", ExpiresAt: exp}, now); err != nil {
			t.Fatal(err)
		}
		if got, err := st.Session(ctx, "t1", check); err != nil || got.DeviceID != device8 || got.AddrKey != "b" ||
			!got.IssuedAt.Equal(now) || !got.ExpiresAt.Equal(exp) {
			t.Fatalf("other device: %+v %v", got, err)
		}
		if err := st.CreateSession(ctx, Session{TokenHash: "old", DeviceID: device8, ExpiresAt: now.Add(time.Minute)}, now); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Session(ctx, "old", now.Add(2*time.Minute)); !errors.Is(err, ErrNotFound) {
			t.Fatalf("expired lookup: %v", err)
		}
		if _, err := st.Session(ctx, "nope", check); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unknown: %v", err)
		}
		if err := st.DeleteSession(ctx, "s3"); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Session(ctx, "s3", check); !errors.Is(err, ErrNotFound) {
			t.Fatalf("deleted: %v", err)
		}
		if err := st.DeleteSession(ctx, "s3"); err != nil {
			t.Fatal(err)
		}
		if err := st.DeleteSession(ctx, "nope"); err != nil {
			t.Fatal(err)
		}
		if err := st.DeleteDeviceSessions(ctx, device7); err != nil {
			t.Fatal(err)
		}
		for _, h := range []string{"s2", "s4", "s8", "s9"} {
			if _, err := st.Session(ctx, h, check); !errors.Is(err, ErrNotFound) {
				t.Fatalf("%s after device delete: %v", h, err)
			}
		}
		if _, err := st.Session(ctx, "t1", check); err != nil {
			t.Fatalf("the other device's session: %v", err)
		}
		if err := st.DeleteDeviceSessions(ctx, 99); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Purge(ctx, now.Add(2*time.Hour), 100); err != nil {
			t.Fatal(err)
		}
	})
}

// fillPool fills the pool of live codes with MaxCodesPerAddr addresses, each holding the maximum.
// addr00 has the oldest code overall, so it is the busiest on a tie.
func fillPool(t *testing.T, st State, base time.Time) {
	t.Helper()
	for i := 0; i < MaxCodesPerAddr; i++ {
		if err := st.IssueCode(ctx, "addr00", fmt.Sprintf("p0000%02d", i), base.Add(time.Duration(i)*time.Millisecond)); err != nil {
			t.Fatalf("issue addr00 %d: %v", i, err)
		}
	}
	seq := 0
	for i := 1; i < MaxCodesPerAddr; i++ {
		for j := 0; j < MaxCodesPerAddr; j++ {
			seq++
			if err := st.IssueCode(ctx, fmt.Sprintf("addr%02d", i), fmt.Sprintf("p%02d%02d", i, j),
				base.Add(time.Second+time.Duration(seq)*time.Millisecond)); err != nil {
				t.Fatalf("issue addr%02d %d: %v", i, j, err)
			}
		}
	}
}

func TestSQLState(t *testing.T) {
	s, y := open(t)
	runStateTests(t, y, func(ids ...int64) {
		for _, id := range ids {
			newMat(t, s, y, id)
		}
	})
}
