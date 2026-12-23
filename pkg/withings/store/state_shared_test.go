package yowstore

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

const ttl = 120 * time.Second

// runStateTests checks the behaviour both implementations of State share. advance moves the clock
// of the backend (a no-op for SQL, whose times come from the arguments).
func runStateTests(t *testing.T, st State) {
	t.Run("codes", func(t *testing.T) {
		for i, c := range []string{"aaa", "bbb", "ccc"} {
			if err := st.IssueCode(ctx, "addr1", c, t0.Add(time.Duration(i)*time.Second), ttl, 3); err != nil {
				t.Fatal(err)
			}
		}
		if err := st.IssueCode(ctx, "addr1", "ddd", t0.Add(4*time.Second), ttl, 3); !errors.Is(err, ErrTooManyCodes) {
			t.Fatalf("per address cap: %v", err)
		}
		if err := st.IssueCode(ctx, "addr2", "aaa", t0.Add(4*time.Second), ttl, 3); !errors.Is(err, ErrDuplicate) {
			t.Fatalf("duplicate: %v", err)
		}
		if err := st.IssueCode(ctx, "addr2", "eee", t0.Add(5*time.Second), ttl, 3); err != nil {
			t.Fatal(err)
		}
		now := t0.Add(10 * time.Second)
		got, err := st.LiveCodes(ctx, now, ttl)
		if err != nil || len(got) != 4 || got[0].Code != "eee" || got[0].AddrKey != "addr2" || got[3].Code != "aaa" || !got[3].IssuedAt.Equal(t0) {
			t.Fatalf("live: %+v %v", got, err)
		}
		if err := st.ConsumeCode(ctx, "bbb", now, ttl); err != nil {
			t.Fatal(err)
		}
		if err := st.ConsumeCode(ctx, "bbb", now, ttl); !errors.Is(err, ErrNotFound) {
			t.Fatalf("second use: %v", err)
		}
		if err := st.ConsumeCode(ctx, "zzz", now, ttl); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unknown: %v", err)
		}
		// Using a code frees nothing of the pool of others; expiry does.
		later := t0.Add(ttl + time.Second) // aaa has expired; ccc (t0+2s) and eee are live
		got, err = st.LiveCodes(ctx, later, ttl)
		if err != nil || len(got) != 2 || got[0].Code != "eee" || got[1].Code != "ccc" {
			t.Fatalf("after expiry: %+v %v", got, err)
		}
		if err := st.ConsumeCode(ctx, "aaa", later, ttl); !errors.Is(err, ErrNotFound) {
			t.Fatalf("expired code: %v", err)
		}
		if _, err := st.PurgeExpired(ctx, later, ttl); err != nil {
			t.Fatal(err)
		}
		if err := st.IssueCode(ctx, "addr1", "fff", later, ttl, 1); !errors.Is(err, ErrTooManyCodes) {
			t.Fatalf("ccc still counts: %v", err)
		}
	})

	t.Run("full pool drops the oldest code of the busiest address", func(t *testing.T) {
		base := t0.Add(24 * time.Hour)
		n := func(i int) string { return fmt.Sprintf("p%04d", i) }
		// 1000 codes from "busy" (the oldest first), 24 from 24 other addresses.
		for i := 0; i < PoolCap; i++ {
			addr := "busy"
			if i >= 1000 {
				addr = fmt.Sprintf("other%d", i)
			}
			if err := st.IssueCode(ctx, addr, n(i), base.Add(time.Duration(i)*time.Millisecond), ttl, 2000); err != nil {
				t.Fatalf("issue %d: %v", i, err)
			}
		}
		now := base.Add(2 * time.Second)
		if err := st.IssueCode(ctx, "late", "newest", now, ttl, 5); err != nil {
			t.Fatal(err)
		}
		got, err := st.LiveCodes(ctx, now, ttl)
		if err != nil || len(got) != PoolCap || got[0].Code != "newest" {
			t.Fatalf("live: %d %v %+v", len(got), err, got[:2])
		}
		for _, c := range got {
			if c.Code == n(0) {
				t.Fatal("the oldest code of the busiest address is still live")
			}
		}
		if err := st.ConsumeCode(ctx, n(1), now, ttl); err != nil {
			t.Fatalf("the next one must stay: %v", err)
		}
	})

	t.Run("sessions", func(t *testing.T) {
		now := t0.Add(48 * time.Hour)
		exp := now.Add(time.Hour)
		if err := st.CreateSession(ctx, Session{TokenHash: "t1", DeviceID: 7, AddrKey: "a", ExpiresAt: exp}, now); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateSession(ctx, Session{TokenHash: "t2", DeviceID: 7, ExpiresAt: now.Add(time.Minute)}, now); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateSession(ctx, Session{TokenHash: "t3", DeviceID: 8, ExpiresAt: exp}, now); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateSession(ctx, Session{TokenHash: "old", DeviceID: 8, ExpiresAt: now}, now); !errors.Is(err, ErrExpired) {
			t.Fatalf("expired session: %v", err)
		}
		got, err := st.Session(ctx, "t1", now)
		if err != nil || got.DeviceID != 7 || got.AddrKey != "a" || !got.ExpiresAt.Equal(exp) || got.TokenHash != "t1" {
			t.Fatalf("get: %+v %v", got, err)
		}
		if _, err := st.Session(ctx, "t2", now.Add(2*time.Minute)); !errors.Is(err, ErrNotFound) {
			t.Fatalf("expired: %v", err)
		}
		if _, err := st.Session(ctx, "nope", now); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unknown: %v", err)
		}
		if err := st.DeleteSession(ctx, "t3"); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Session(ctx, "t3", now); !errors.Is(err, ErrNotFound) {
			t.Fatalf("deleted: %v", err)
		}
		if err := st.DeleteDeviceSessions(ctx, 7); err != nil {
			t.Fatal(err)
		}
		for _, h := range []string{"t1", "t2"} {
			if _, err := st.Session(ctx, h, now); !errors.Is(err, ErrNotFound) {
				t.Fatalf("%s after device delete: %v", h, err)
			}
		}
		if err := st.DeleteDeviceSessions(ctx, 99); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSQLState(t *testing.T) {
	_, y := open(t)
	runStateTests(t, y)
}
