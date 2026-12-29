package sqlstore

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

func clipAudio(tag byte) []byte {
	b := make([]byte, 44+8)
	copy(b, "RIFF")
	copy(b[8:], "WAVE")
	for i := 44; i < len(b); i++ {
		b[i] = tag + byte(i)
	}
	return b
}

func clipModel(id string, offset time.Duration) models.SleepClip {
	return models.SleepClip{
		ClipID: id, Start: sleepT0.Add(offset), DurationMs: 4000, SampleRate: 4076, Shift: 1,
	}
}

func TestSleepClipStoreRefusesWhatItCannotKeep(t *testing.T) {
	ctx := context.Background()
	b := newStore(t).BodyStore
	at := sleepT0
	good := clipModel("c", 0)
	mut := func(f func(*models.SleepClip)) models.SleepClip {
		c := good
		f(&c)
		return c
	}
	for name, run := range map[string]func() error{
		"no device": func() error {
			_, err := b.PutSleepClip(ctx, "", 1, good, clipAudio(1))
			return err
		},
		"negative user": func() error {
			_, err := b.PutSleepClip(ctx, "d", -1, good, clipAudio(1))
			return err
		},
		"empty clip id": func() error {
			_, err := b.PutSleepClip(ctx, "d", 1, mut(func(c *models.SleepClip) { c.ClipID = "" }), clipAudio(1))
			return err
		},
		"long clip id": func() error {
			_, err := b.PutSleepClip(ctx, "d", 1, mut(func(c *models.SleepClip) { c.ClipID = strings.Repeat("x", models.MaxSleepClipID+1) }), clipAudio(1))
			return err
		},
		"no start": func() error {
			_, err := b.PutSleepClip(ctx, "d", 1, mut(func(c *models.SleepClip) { c.Start = time.Time{} }), clipAudio(1))
			return err
		},
		"no duration": func() error {
			_, err := b.PutSleepClip(ctx, "d", 1, mut(func(c *models.SleepClip) { c.DurationMs = 0 }), clipAudio(1))
			return err
		},
		"long duration": func() error {
			_, err := b.PutSleepClip(ctx, "d", 1, mut(func(c *models.SleepClip) { c.DurationMs = models.MaxSleepClipDurationMs + 1 }), clipAudio(1))
			return err
		},
		"slow rate": func() error {
			_, err := b.PutSleepClip(ctx, "d", 1, mut(func(c *models.SleepClip) { c.SampleRate = models.MinSleepClipRate - 1 }), clipAudio(1))
			return err
		},
		"fast rate": func() error {
			_, err := b.PutSleepClip(ctx, "d", 1, mut(func(c *models.SleepClip) { c.SampleRate = models.MaxSleepClipRate + 1 }), clipAudio(1))
			return err
		},
		"negative shift": func() error {
			_, err := b.PutSleepClip(ctx, "d", 1, mut(func(c *models.SleepClip) { c.Shift = -1 }), clipAudio(1))
			return err
		},
		"large shift": func() error {
			_, err := b.PutSleepClip(ctx, "d", 1, mut(func(c *models.SleepClip) { c.Shift = models.MaxSleepClipShift + 1 }), clipAudio(1))
			return err
		},
		"no audio": func() error {
			_, err := b.PutSleepClip(ctx, "d", 1, good, nil)
			return err
		},
		"huge audio": func() error {
			_, err := b.PutSleepClip(ctx, "d", 1, good, make([]byte, models.MaxSleepClipAudio+1))
			return err
		},
		"spans without device": func() error { return e1(b.ListUnassignedSleepClips(ctx, "", at, at)) },
		"claim without user":   func() error { return e1(b.ClaimSleepClips(ctx, "d", at, at.Add(time.Hour), 0)) },
		"claim without window": func() error { return e1(b.ClaimSleepClips(ctx, "d", at, at, 1)) },
		"delete without device": func() error {
			return e1(b.DeleteUnassignedSleepClips(ctx, "", at, at.Add(time.Hour)))
		},
		"delete ref without device": func() error { return b.DeleteSleepClipRef(ctx, "", "c") },
		"delete ref without clip":   func() error { return b.DeleteSleepClipRef(ctx, "d", "") },
		"delete ref long clip": func() error {
			return b.DeleteSleepClipRef(ctx, "d", strings.Repeat("x", models.MaxSleepClipID+1))
		},
	} {
		if err := run(); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSleepClipsUploadListAudioClaimDeleteAndPurge(t *testing.T) {
	ctx := context.Background()
	b := newStore(t).BodyStore
	const dev = "device:clips"
	a := clipAudio(1)
	c1 := clipModel("c1", 0)
	got, err := b.PutSleepClip(ctx, dev, 5, c1, a)
	if err != nil || got.ID == 0 || got.UserID != 5 || got.ClipID != "c1" || !got.Start.Equal(sleepT0) ||
		got.DurationMs != 4000 || got.SampleRate != 4076 || got.Shift != 1 || got.Size != len(a) || got.CreatedAt.IsZero() {
		t.Fatalf("put: %+v, %v", got, err)
	}
	v1, _ := b.BodyVersion(ctx, 5)
	if v1 == 0 {
		t.Fatal("the body version did not grow")
	}
	wideFrom, wideTo := sleepT0.Add(-time.Hour), sleepT0.Add(4*time.Hour)
	list, err := b.ListSleepClips(ctx, 5, wideFrom, wideTo)
	if err != nil || len(list) != 1 || list[0].ID != got.ID || list[0].ClipID != "c1" {
		t.Fatalf("list: %+v, %v", list, err)
	}
	if win, err := b.ListSleepClips(ctx, 5, sleepT0.Add(time.Minute), wideTo); err != nil || len(win) != 0 {
		t.Fatalf("window: %+v, %v", win, err)
	}
	if win, err := b.ListSleepClips(ctx, 5, time.Time{}, time.Time{}); err != nil || len(win) != 1 {
		t.Fatalf("all: %+v, %v", win, err)
	}
	if audio, err := b.SleepClipAudio(ctx, 5, got.ID); err != nil || !bytes.Equal(audio, a) {
		t.Fatalf("audio: %x, %v", audio, err)
	}
	if _, err := b.SleepClipAudio(ctx, 9, got.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another user's audio: %v", err)
	}
	if list, err := b.ListSleepClips(ctx, 9, wideFrom, wideTo); err != nil || len(list) != 0 {
		t.Fatalf("another user's list: %+v, %v", list, err)
	}

	// An identical resend changes nothing and leaves the version alone.
	again, err := b.PutSleepClip(ctx, dev, 5, c1, a)
	if err != nil || again.ID != got.ID {
		t.Fatalf("repeat: %+v, %v", again, err)
	}
	if v, _ := b.BodyVersion(ctx, 5); v != v1 {
		t.Errorf("version %d -> %d on a repeat", v1, v)
	}
	// A resend for nobody keeps the owner; changed content updates in place and bumps that owner.
	c1b := c1
	c1b.DurationMs = 5000
	b2 := clipAudio(2)
	again, err = b.PutSleepClip(ctx, dev, 0, c1b, b2)
	if err != nil || again.ID != got.ID || again.UserID != 5 || again.DurationMs != 5000 || again.Size != len(b2) {
		t.Fatalf("updated resend: %+v, %v", again, err)
	}
	if v, _ := b.BodyVersion(ctx, 5); v != v1+1 {
		t.Errorf("version after update = %d, want %d", v, v1+1)
	}
	if audio, err := b.SleepClipAudio(ctx, 5, got.ID); err != nil || !bytes.Equal(audio, b2) {
		t.Fatalf("updated audio: %x, %v", audio, err)
	}

	// Two different rows matching the clip id and start time of one upload is a conflict.
	c3 := clipModel("c3", 20*time.Minute)
	if _, err := b.PutSleepClip(ctx, dev, 5, c3, clipAudio(3)); err != nil {
		t.Fatal(err)
	}
	conflict := clipModel("c1", 20*time.Minute)
	if _, err := b.PutSleepClip(ctx, dev, 5, conflict, clipAudio(4)); !errors.Is(err, store.ErrExists) {
		t.Fatalf("conflict: %v", err)
	}

	// An unassigned clip can be listed and claimed; the owner then sees it.
	u := clipModel("c4", 40*time.Minute)
	ub := clipAudio(4)
	uc, err := b.PutSleepClip(ctx, dev, 0, u, ub)
	if err != nil || uc.UserID != 0 {
		t.Fatalf("unassigned: %+v, %v", uc, err)
	}
	un, err := b.ListUnassignedSleepClips(ctx, dev, sleepT0.Add(30*time.Minute), sleepT0.Add(50*time.Minute))
	if err != nil || len(un) != 1 || un[0].ID != uc.ID {
		t.Fatalf("unassigned list: %+v, %v", un, err)
	}
	if audio, err := b.SleepClipAudio(ctx, 0, uc.ID); err != nil || !bytes.Equal(audio, ub) {
		t.Fatalf("unassigned audio: %x, %v", audio, err)
	}
	// Resending the unassigned clip for a user moves it to that user.
	moved, err := b.PutSleepClip(ctx, dev, 7, u, ub)
	if err != nil || moved.ID != uc.ID || moved.UserID != 7 {
		t.Fatalf("move on upload: %+v, %v", moved, err)
	}
	if un, _ := b.ListUnassignedSleepClips(ctx, dev, time.Time{}, time.Time{}); len(un) != 0 {
		t.Fatalf("still unassigned: %+v", un)
	}
	if list, err := b.ListSleepClips(ctx, 7, wideFrom, wideTo); err != nil || len(list) != 1 {
		t.Fatalf("new owner: %+v, %v", list, err)
	}
	if _, err := b.SleepClipAudio(ctx, 7, uc.ID); err != nil {
		t.Fatalf("new owner audio: %v", err)
	}
	if _, err := b.SleepClipAudio(ctx, 8, uc.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("old user audio: %v", err)
	}

	// Claim moves unassigned clips of a window in one step.
	c5 := clipModel("c5", 50*time.Minute)
	cl, err := b.PutSleepClip(ctx, dev, 0, c5, clipAudio(5))
	if err != nil {
		t.Fatal(err)
	}
	n, err := b.ClaimSleepClips(ctx, dev, sleepT0.Add(45*time.Minute), sleepT0.Add(55*time.Minute), 9)
	if err != nil || n != 1 {
		t.Fatalf("claim: %d %v", n, err)
	}
	if _, err := b.SleepClipAudio(ctx, 9, cl.ID); err != nil {
		t.Fatalf("claimed audio: %v", err)
	}
	if _, err := b.ClaimSleepClips(ctx, dev, sleepT0.Add(45*time.Minute), sleepT0.Add(55*time.Minute), 9); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("claim twice: %v", err)
	}

	// Delete unassigned clips of a window; another owner's clip is not affected.
	c6 := clipModel("c6", 60*time.Minute)
	if _, err := b.PutSleepClip(ctx, dev, 0, c6, clipAudio(6)); err != nil {
		t.Fatal(err)
	}
	c7 := clipModel("c7", 70*time.Minute)
	if _, err := b.PutSleepClip(ctx, dev, 0, c7, clipAudio(7)); err != nil {
		t.Fatal(err)
	}
	n, err = b.DeleteUnassignedSleepClips(ctx, dev, sleepT0.Add(55*time.Minute), sleepT0.Add(65*time.Minute))
	if err != nil || n != 1 {
		t.Fatalf("delete unassigned: %d %v", n, err)
	}
	if n, err = b.DeleteUnassignedSleepClips(ctx, dev, sleepT0.Add(55*time.Minute), sleepT0.Add(65*time.Minute)); err != nil || n != 0 {
		t.Fatalf("delete unassigned twice: %d %v", n, err)
	}
	if left, _ := b.ListUnassignedSleepClips(ctx, dev, time.Time{}, time.Time{}); len(left) != 1 || left[0].ClipID != "c7" {
		t.Fatalf("unassigned left: %+v", left)
	}

	// Delete an owned clip.
	v7, _ := b.BodyVersion(ctx, 7)
	if err := b.DeleteSleepClip(ctx, 7, uc.ID); err != nil {
		t.Fatalf("delete owned: %v", err)
	}
	if err := b.DeleteSleepClip(ctx, 7, uc.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete owned twice: %v", err)
	}
	if err := b.DeleteSleepClip(ctx, 9, uc.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete another's: %v", err)
	}
	if v, _ := b.BodyVersion(ctx, 7); v != v7+1 {
		t.Errorf("version after delete = %d, want %d", v, v7+1)
	}

	// Purge removes clips received before the cutoff, in batches, and bumps their owners.
	old := sleepPurgeBatch
	sleepPurgeBatch = 1
	t.Cleanup(func() { sleepPurgeBatch = old })
	cutoff := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := b.db.ExecContext(ctx, `UPDATE sleep_clips SET created_at = ? WHERE id IN (?, ?)`, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), got.ID, cl.ID); err != nil {
		t.Fatal(err)
	}
	v9, _ := b.BodyVersion(ctx, 9)
	purged, err := b.PurgeSleepClips(ctx, cutoff)
	if err != nil || purged != 2 {
		t.Fatalf("purge: %d %v", purged, err)
	}
	if list, _ := b.ListSleepClips(ctx, 5, time.Time{}, time.Time{}); len(list) != 1 || list[0].ClipID != "c3" {
		t.Fatalf("remaining clips of 5: %+v", list)
	}
	if list, _ := b.ListSleepClips(ctx, 9, time.Time{}, time.Time{}); len(list) != 0 {
		t.Fatalf("remaining clips of 9: %+v", list)
	}
	if v, _ := b.BodyVersion(ctx, 9); v != v9+1 {
		t.Errorf("version after purge = %d, want %d", v, v9+1)
	}
	if left, _ := b.ListUnassignedSleepClips(ctx, dev, time.Time{}, time.Time{}); len(left) != 1 {
		t.Fatalf("recent unassigned clip was purged: %+v", left)
	}
}

func TestDeleteSleepClipRefRemovesOwnedAndUnassignedClipsAndBumpsTheOwner(t *testing.T) {
	ctx := context.Background()
	b := newStore(t).BodyStore
	const dev = "device:ref"
	owned, err := b.PutSleepClip(ctx, dev, 5, clipModel("owned", 0), clipAudio(1))
	if err != nil {
		t.Fatal(err)
	}
	free, err := b.PutSleepClip(ctx, dev, 0, clipModel("free", time.Minute), clipAudio(2))
	if err != nil {
		t.Fatal(err)
	}
	v5, _ := b.BodyVersion(ctx, 5)
	if err := b.DeleteSleepClipRef(ctx, dev, "owned"); err != nil {
		t.Fatalf("delete owned by ref: %v", err)
	}
	if _, err := b.SleepClipAudio(ctx, 5, owned.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("owned clip after delete by ref: %v", err)
	}
	if v, _ := b.BodyVersion(ctx, 5); v != v5+1 {
		t.Errorf("version after delete by ref = %d, want %d", v, v5+1)
	}
	if err := b.DeleteSleepClipRef(ctx, dev, "owned"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete owned by ref twice: %v", err)
	}
	if err := b.DeleteSleepClipRef(ctx, "device:other", "free"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete on another device: %v", err)
	}
	if err := b.DeleteSleepClipRef(ctx, dev, "free"); err != nil {
		t.Fatalf("delete unassigned by ref: %v", err)
	}
	if _, err := b.SleepClipAudio(ctx, 0, free.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unassigned clip after delete by ref: %v", err)
	}
	if un, err := b.ListUnassignedSleepClips(ctx, dev, time.Time{}, time.Time{}); err != nil || len(un) != 0 {
		t.Fatalf("unassigned after delete by ref: %+v %v", un, err)
	}
}

func TestEveryDeviceKeepsAtMostTheNewestClips(t *testing.T) {
	ctx := context.Background()
	b := newStore(t).BodyStore
	const dev = "device:cap"
	first := clipModel("c0", 0)
	firstOwned, err := b.PutSleepClip(ctx, dev, 9, first, clipAudio(0))
	if err != nil {
		t.Fatal(err)
	}
	v9, _ := b.BodyVersion(ctx, 9)
	for i := 1; i <= models.MaxSleepClipsPerDevice; i++ {
		c := clipModel("c"+strconv.Itoa(i), time.Duration(i)*time.Minute)
		if _, err := b.PutSleepClip(ctx, dev, 0, c, clipAudio(byte(i))); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := b.db.NewRaw(`SELECT COUNT(*) FROM sleep_clips WHERE device_ref = ?`, dev).Scan(ctx, &count); err != nil || count != models.MaxSleepClipsPerDevice {
		t.Fatalf("count = %d, %v", count, err)
	}
	if list, _ := b.ListUnassignedSleepClips(ctx, dev, time.Time{}, time.Time{}); len(list) != models.MaxSleepClipsPerDevice || list[0].ClipID != "c1" {
		t.Fatalf("kept: len %d first %q", len(list), list[0].ClipID)
	}
	if _, err := b.SleepClipAudio(ctx, 9, firstOwned.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("oldest owned clip is still there: %v", err)
	}
	if v, _ := b.BodyVersion(ctx, 9); v != v9+1 {
		t.Errorf("version after dropping oldest = %d, want %d", v, v9+1)
	}
}

func TestSleepClipsAreDeletedWithTheirOwnerAndListedInBodyUserIDs(t *testing.T) {
	ctx := context.Background()
	b := newStore(t).BodyStore
	const dev = "device:del"
	owned, err := b.PutSleepClip(ctx, dev, 42, clipModel("owned", 0), clipAudio(1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.PutSleepClip(ctx, dev, 0, clipModel("free", time.Minute), clipAudio(2)); err != nil {
		t.Fatal(err)
	}
	ids, err := b.BodyUserIDs(ctx)
	if err != nil || len(ids) != 1 || ids[0] != 42 {
		t.Fatalf("user ids before delete: %v, %v", ids, err)
	}
	if err := b.DeleteUserBodyData(ctx, 42); err != nil {
		t.Fatal(err)
	}
	if list, _ := b.ListSleepClips(ctx, 42, time.Time{}, time.Time{}); len(list) != 0 {
		t.Fatalf("clips left: %+v", list)
	}
	if _, err := b.SleepClipAudio(ctx, 42, owned.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("audio left: %v", err)
	}
	if un, _ := b.ListUnassignedSleepClips(ctx, dev, time.Time{}, time.Time{}); len(un) != 1 {
		t.Fatalf("unassigned clip was deleted with user 42: %+v", un)
	}
	if ids, _ := b.BodyUserIDs(ctx); len(ids) != 0 {
		t.Fatalf("user ids after delete: %v", ids)
	}
}

func TestSleepClipAudioIsEncryptedAtRestFollowsRekeyAndIsBoundToItsRow(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "body.db")
	audio := clipAudio(7)
	s := openFile(t, path, WithCipher(cipherWith(t, 1)))
	got, err := s.PutSleepClip(ctx, "device:enc", 5, clipModel("c1", 0), audio)
	if err != nil {
		t.Fatal(err)
	}
	raw := rawColumn(t, s, `SELECT data FROM sleep_clips`)
	uid := rawColumn(t, s, `SELECT row_uid FROM sleep_clips`)
	if !strings.HasPrefix(raw, encV2) || strings.Contains(raw, "RIFF") || strings.Contains(raw, "UklGR") {
		t.Fatalf("audio is not encrypted: %q", raw)
	}
	if _, _, err := s.BodyStore.cipher.open(raw, sleepClipContext(6, uid)); err == nil {
		t.Error("audio opened for another user")
	}
	if _, _, err := s.BodyStore.cipher.open(raw, sleepClipContext(5, "another-row")); err == nil {
		t.Error("audio opened for another row")
	}
	s.Close()

	if _, err := Open(ctx, DriverSQLite, "file:"+path, WithCipher(cipherWith(t, 2))); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("wrong key: %v", err)
	}
	rot := openFile(t, path, WithCipher(cipherWith(t, 2, 1)))
	if gotAudio, err := rot.SleepClipAudio(ctx, 5, got.ID); err != nil || !bytes.Equal(gotAudio, audio) {
		t.Fatalf("audio with previous key: %v", err)
	}
	dry, err := rot.BodyStore.Rekey(ctx, true)
	if err != nil || dry.Changed != 1 {
		t.Fatalf("dry rekey: %+v %v", dry, err)
	}
	done, err := rot.BodyStore.Rekey(ctx, false)
	if err != nil || done.Changed != 1 {
		t.Fatalf("rekey: %+v %v", done, err)
	}
	if again, err := rot.BodyStore.Rekey(ctx, false); err != nil || again.Changed != 0 || again.Current != 1 {
		t.Fatalf("second rekey: %+v %v", again, err)
	}
	rot.Close()
	only, err := OpenBody(ctx, DriverSQLite, "file:"+path, WithCipher(cipherWith(t, 2)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { only.Close() })
	if gotAudio, err := only.SleepClipAudio(ctx, 5, got.ID); err != nil || !bytes.Equal(gotAudio, audio) {
		t.Fatalf("audio after rekey: %v", err)
	}
	// Moved to another row, the ciphertext no longer opens.
	if _, err := only.db.ExecContext(ctx, `UPDATE sleep_clips SET row_uid = 'moved'`); err != nil {
		t.Fatal(err)
	}
	if _, err := only.SleepClipAudio(ctx, 5, got.ID); err == nil {
		t.Error("moved audio opened")
	}
}

func TestSleepClipAudioWrittenWithoutAKeyIsEncryptedOnTheNextStart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "body.db")
	audio := clipAudio(3)
	plain := openFile(t, path)
	got, err := plain.PutSleepClip(ctx, "device:enc", 5, clipModel("c1", 0), audio)
	if err != nil {
		t.Fatal(err)
	}
	raw := rawColumn(t, plain, `SELECT data FROM sleep_clips`)
	if strings.HasPrefix(raw, encPrefix) || strings.Contains(raw, "RIFF") {
		t.Fatalf("without a key: %q", raw)
	}
	if gotAudio, err := plain.SleepClipAudio(ctx, 5, got.ID); err != nil || !bytes.Equal(gotAudio, audio) {
		t.Fatalf("plain audio: %v", err)
	}
	plain.Close()

	keyed := openFile(t, path, WithCipher(cipherWith(t, 1)))
	if raw := rawColumn(t, keyed, `SELECT data FROM sleep_clips`); !strings.HasPrefix(raw, encV2) {
		t.Fatalf("after enabling a key: %q", raw)
	}
	if gotAudio, err := keyed.SleepClipAudio(ctx, 5, got.ID); err != nil || !bytes.Equal(gotAudio, audio) {
		t.Fatalf("audio after enabling a key: %v", err)
	}
	if has, err := keyed.HasEncryptedValues(ctx); err != nil || !has {
		t.Fatalf("HasEncryptedValues = %v, %v", has, err)
	}
}

func TestTheFirstEncryptedBodyRowCanBeASleepClip(t *testing.T) {
	ctx := context.Background()
	s := openFile(t, filepath.Join(t.TempDir(), "a.db"), WithCipher(cipherWith(t, 1)))
	if _, err := s.PutSleepClip(ctx, "device:enc", 5, clipModel("c1", 0), clipAudio(1)); err != nil {
		t.Fatal(err)
	}
	if err := s.ExecForTests(ctx, `DELETE FROM body_meta`); err != nil {
		t.Fatal(err)
	}
	value, sealCtx, found, err := firstEncryptedBody(ctx, s.db)
	if err != nil || !found || !strings.HasPrefix(value, encV2) || !strings.HasPrefix(sealCtx, "sleep_clip:5:") {
		t.Fatalf("first encrypted body: %q %q %v %v", value, sealCtx, found, err)
	}
}

func TestCopyCarriesSleepClips(t *testing.T) {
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
	a := clipAudio(1)
	owned, err := src.PutSleepClip(ctx, "device:copy", u.ID, clipModel("owned", 0), a)
	if err != nil {
		t.Fatal(err)
	}
	free, err := src.PutSleepClip(ctx, "device:copy", 0, clipModel("free", time.Minute), a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Copy(ctx, src, dst); err != nil {
		t.Fatal(err)
	}
	got, err := dst.ListSleepClips(ctx, u.ID, time.Time{}, time.Time{})
	if err != nil || len(got) != 1 || got[0].ID != owned.ID || got[0].ClipID != "owned" || got[0].Size != len(a) {
		t.Fatalf("copied clips: %+v, %v", got, err)
	}
	if audio, err := dst.SleepClipAudio(ctx, u.ID, owned.ID); err != nil || !bytes.Equal(audio, a) {
		t.Fatalf("copied audio: %v", err)
	}
	un, err := dst.ListUnassignedSleepClips(ctx, "device:copy", time.Time{}, time.Time{})
	if err != nil || len(un) != 1 || un[0].ID != free.ID || un[0].ClipID != "free" {
		t.Fatalf("copied unassigned: %+v, %v", un, err)
	}
	if audio, err := dst.SleepClipAudio(ctx, 0, free.ID); err != nil || !bytes.Equal(audio, a) {
		t.Fatalf("copied unassigned audio: %v", err)
	}
}

func TestUpgradingTheBodySchemaAddsSleepClipsWithoutLosingData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "body.db")
	b, err := OpenBody(ctx, DriverSQLite, "file:"+path, WithoutMigrate())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.provider().UpTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	if _, err := b.PutSleep(ctx, "device:old", 1, []models.SleepMinute{slMin(0, false, 60)}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if v, _ := b.SchemaVersion(ctx); v != 7 {
		t.Fatalf("schema version %d", v)
	}
	if ms, err := b.ListSleepMinutes(ctx, 1, time.Time{}, time.Time{}); err != nil || len(ms) != 1 {
		t.Fatalf("sleep minutes after upgrade: %+v, %v", ms, err)
	}
	if _, err := b.PutSleepClip(ctx, "device:new", 1, clipModel("c1", 0), clipAudio(1)); err != nil {
		t.Fatalf("put clip after upgrade: %v", err)
	}
	if _, err := b.provider().DownTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	if n := rawBody(t, b, `SELECT COUNT(*) FROM sqlite_master WHERE name = 'sleep_clips'`); n != "0" {
		t.Fatalf("sleep_clips after down: %s", n)
	}
	if ms, err := b.ListSleepMinutes(ctx, 1, time.Time{}, time.Time{}); err != nil || len(ms) != 1 {
		t.Fatalf("sleep minutes after down: %+v, %v", ms, err)
	}
	if _, err := b.provider().UpTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	b.Close()
}

func TestParallelSleepClipUploadsAndClaimsKeepOneCopyWithOneOwner(t *testing.T) {
	ctx := context.Background()
	var b *BodyStore = openBodyFile(t, filepath.Join(t.TempDir(), "body.db"), WithCipher(cipherWith(t, 7)))
	if os.Getenv("DEXAFIX_TEST_POSTGRES_DSN") != "" {
		b = newStore(t).BodyStore
	}
	for round := range 5 {
		dev := "device:" + string(rune('a'+round))
		c := clipModel("same", 0)
		a := clipAudio(1)
		var wg sync.WaitGroup
		errs := make([]error, 4)
		for i := range errs {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				_, errs[i] = b.PutSleepClip(ctx, dev, 0, c, a)
			}(i)
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("round %d upload %d: %v", round, i, err)
			}
		}
		var n int
		if err := b.db.NewRaw(`SELECT COUNT(*) FROM sleep_clips WHERE device_ref = ?`, dev).Scan(ctx, &n); err != nil || n != 1 {
			t.Fatalf("round %d: %d clips, %v", round, n, err)
		}
		won := make(chan int64, 4)
		for u := range int64(4) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := b.ClaimSleepClips(ctx, dev, sleepT0.Add(-time.Minute), sleepT0.Add(time.Minute), 10+u)
				switch {
				case err == nil:
					won <- u
				case !errors.Is(err, store.ErrNotFound):
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		if len(won) != 1 {
			t.Fatalf("round %d: %d winners", round, len(won))
		}
	}
}

func TestASleepClipThatCannotBeOpenedIsReported(t *testing.T) {
	ctx := context.Background()
	b := newStore(t).BodyStore
	got, err := b.PutSleepClip(ctx, "device:bad", 5, clipModel("c1", 0), clipAudio(1))
	if err != nil {
		t.Fatal(err)
	}
	if err := execBody(b, `UPDATE sleep_clips SET data = 'not base64!'`); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SleepClipAudio(ctx, 5, got.ID); err == nil || !strings.Contains(err.Error(), "sleep clip") {
		t.Fatalf("read bad clip: %v", err)
	}
	if _, err := b.PutSleepClip(ctx, "device:bad", 5, clipModel("c1", 0), clipAudio(1)); err == nil || !strings.Contains(err.Error(), "sleep clip") {
		t.Fatalf("resend over bad clip: %v", err)
	}
	if err := execBody(b, `UPDATE sleep_clips SET user_id = 0 WHERE id = `+strconv.FormatInt(got.ID, 10)); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ClaimSleepClips(ctx, "device:bad", sleepT0.Add(-time.Minute), sleepT0.Add(time.Minute), 7); err == nil || !strings.Contains(err.Error(), "sleep clip") {
		t.Fatalf("claim over bad clip: %v", err)
	}
}

// Every statement of the cap of clips per device reports its failure.
func TestThePerDeviceClipCapReportsADatabaseFailure(t *testing.T) {
	seed := func(t *testing.T, s *Store) faultData {
		for i := range models.MaxSleepClipsPerDevice {
			c := clipModel("cap-"+strconv.Itoa(i), time.Duration(i)*time.Minute)
			if _, err := s.BodyStore.PutSleepClip(context.Background(), "device:cap", 0, c, clipAudio(byte(i))); err != nil {
				t.Fatal(err)
			}
		}
		return faultData{}
	}
	n := failEveryStatement(t, nil, seed, func(c context.Context, s *Store, _ faultData) error {
		_, err := s.BodyStore.PutSleepClip(c, "device:cap", 0, clipModel("cap-over", time.Duration(models.MaxSleepClipsPerDevice)*time.Minute), clipAudio(9))
		return err
	})
	if n == 0 {
		t.Fatal("the operation sent no statement")
	}
}
