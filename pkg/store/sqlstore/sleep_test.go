package sqlstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

var sleepT0 = time.Date(2026, 3, 1, 23, 0, 0, 0, time.UTC)

func slMin(offset time.Duration, detail bool, hr int) models.SleepMinute {
	return models.SleepMinute{At: sleepT0.Add(offset).Unix(), Detail: detail, HRTenths: &hr}
}

func slRec(id string, offset time.Duration, raw string) models.SleepRecord {
	start := sleepT0.Add(offset)
	r := models.SleepRecord{Kind: models.SleepRecordSummary, ExternalID: id, Start: start, End: start.Add(time.Hour)}
	if raw != "" {
		r.Raw = []byte(raw)
	}
	return r
}

func slPut(t *testing.T, b *BodyStore, device string, user int64, ms []models.SleepMinute, rs ...models.SleepRecord) store.SleepCounts {
	t.Helper()
	n, err := b.PutSleep(context.Background(), device, user, ms, rs)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func slHRs(t *testing.T, b *BodyStore, user int64) (out []int) {
	t.Helper()
	ms, err := b.ListSleepMinutes(context.Background(), user, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		out = append(out, *m.HRTenths)
	}
	return out
}

func TestSleepStoreRefusesWhatItCannotKeep(t *testing.T) {
	ctx := context.Background()
	b := newStore(t).BodyStore
	at := sleepT0
	good := slRec("a", 0, "")
	mut := func(f func(*models.SleepRecord)) []models.SleepRecord {
		r := good
		f(&r)
		return []models.SleepRecord{r}
	}
	for name, run := range map[string]func() error{
		"no device":           func() error { return e1(b.PutSleep(ctx, "", 1, nil, nil)) },
		"negative user":       func() error { return e1(b.PutSleep(ctx, "d", -1, nil, nil)) },
		"minute without time": func() error { return e1(b.PutSleep(ctx, "d", 1, []models.SleepMinute{{}}, nil)) },
		"unknown kind": func() error {
			return e1(b.PutSleep(ctx, "d", 1, nil, mut(func(r *models.SleepRecord) { r.Kind = "x" })))
		},
		"no external id": func() error {
			return e1(b.PutSleep(ctx, "d", 1, nil, mut(func(r *models.SleepRecord) { r.ExternalID = "" })))
		},
		"no start": func() error {
			return e1(b.PutSleep(ctx, "d", 1, nil, mut(func(r *models.SleepRecord) { r.Start = time.Time{} })))
		},
		"ends early": func() error {
			return e1(b.PutSleep(ctx, "d", 1, nil, mut(func(r *models.SleepRecord) { r.End = at.Add(-time.Hour) })))
		},
		"bad raw": func() error {
			return e1(b.PutSleep(ctx, "d", 1, nil, mut(func(r *models.SleepRecord) { r.Raw = []byte("{") })))
		},
		"spans without device": func() error { return e1(b.ListUnassignedSleepSpans(ctx, "", at, at)) },
		"claim without user":   func() error { return e1(b.ClaimSleep(ctx, "d", at, at.Add(time.Hour), 0)) },
		"claim without window": func() error { return e1(b.ClaimSleep(ctx, "d", at, at, 1)) },
		"delete without device": func() error {
			return e1(b.DeleteUnassignedSleep(ctx, "", at, at.Add(time.Hour)))
		},
	} {
		if err := run(); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSleepUploadsKeepTheLastDuplicateAndTheNewestMinuteOfAnyMat(t *testing.T) {
	ctx := context.Background()
	b := newStore(t).BodyStore
	if _, err := b.LastSleep(ctx, 5); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("nothing yet: %v", err)
	}
	n := slPut(t, b, "d1", 5, []models.SleepMinute{slMin(0, false, 1), slMin(0, false, 2)}, slRec("a", 0, `{"v":1}`), slRec("a", 0, `{"v":2}`))
	if n != (store.SleepCounts{Minutes: 1, Records: 1}) || !slices.Equal(slHRs(t, b, 5), []int{2}) {
		t.Fatalf("%+v %v", n, slHRs(t, b, 5))
	}
	slPut(t, b, "d2", 5, []models.SleepMinute{slMin(30*time.Minute, false, 3)})
	slPut(t, b, "d3", 5, []models.SleepMinute{slMin(10*time.Minute, false, 4)})
	last, err := b.LastSleep(ctx, 5)
	if err != nil || *last.HRTenths != 3 {
		t.Fatalf("last: %+v %v", last, err)
	}
	// A record without a raw document reads back without one.
	slPut(t, b, "d1", 6, nil, slRec("empty", 0, ""))
	rs, err := b.ListSleepRecords(ctx, 6, sleepT0, sleepT0.Add(time.Hour))
	if err != nil || len(rs) != 1 || rs[0].Raw != nil {
		t.Fatalf("%+v %v", rs, err)
	}
}

func TestAClaimMergesIntoWhatTheUserAlreadyHasOfThatHour(t *testing.T) {
	ctx := context.Background()
	b := newStore(t).BodyStore
	slPut(t, b, "d", 0, []models.SleepMinute{slMin(time.Minute, false, 1)})
	slPut(t, b, "d", 5, []models.SleepMinute{slMin(0, false, 2)})
	slPut(t, b, "d", 6, []models.SleepMinute{slMin(2*time.Minute, false, 3)})
	n, err := b.ClaimSleep(ctx, "d", sleepT0, sleepT0.Add(time.Hour), 5)
	if err != nil || n.Minutes != 1 || !slices.Equal(slHRs(t, b, 5), []int{2, 1}) || !slices.Equal(slHRs(t, b, 6), []int{3}) {
		t.Fatalf("%+v %v %v", n, slHRs(t, b, 5), err)
	}
	// Both an unassigned copy and an owned one of a minute cannot be made by uploads; a claim still
	// merges by the same rule when the rows are there.
	for _, c := range []struct {
		ownedDetail bool
		want        int
	}{{false, 8}, {true, 7}} {
		dev := "m" + string(rune('0'+c.want))
		slPut(t, b, dev, 0, []models.SleepMinute{slMin(0, false, 8)})
		slPut(t, b, dev+"x", 9, []models.SleepMinute{slMin(0, c.ownedDetail, 7)})
		var row sleepHourRow
		if err := b.db.NewSelect().Model(&row).Where("device_ref = ?", dev+"x").Scan(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := b.db.ExecContext(ctx, `UPDATE sleep_hours SET device_ref = ? WHERE id = ?`, dev, row.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := b.ClaimSleep(ctx, dev, sleepT0, sleepT0.Add(time.Hour), 9); err != nil {
			t.Fatal(err)
		}
		ms, _ := b.ListSleepMinutes(ctx, 9, time.Time{}, time.Time{})
		if *ms[len(ms)-1].HRTenths != c.want && *ms[0].HRTenths != c.want {
			t.Fatalf("detail=%v: %+v", c.ownedDetail, ms)
		}
		if _, err := b.db.ExecContext(ctx, `DELETE FROM sleep_hours WHERE user_id = 9`); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPurgingSleepWorksThroughSeveralBatches(t *testing.T) {
	ctx := context.Background()
	b := newStore(t).BodyStore
	old := sleepPurgeBatch
	sleepPurgeBatch = 1
	t.Cleanup(func() { sleepPurgeBatch = old })
	slPut(t, b, "d", 0, []models.SleepMinute{slMin(0, false, 1), slMin(time.Hour, false, 2), slMin(time.Hour+30*time.Minute, false, 3), slMin(2*time.Hour, false, 4)},
		slRec("a", 0, `{}`), slRec("b", time.Minute, `{}`), slRec("new", 3*time.Hour, `{}`))
	slPut(t, b, "d", 5, []models.SleepMinute{slMin(time.Minute, false, 9)})
	// The cutoff is inside the second hour: one minute of it stays, and so does the hour at the cutoff.
	n, err := b.PurgeUnassignedSleep(ctx, sleepT0.Add(time.Hour+time.Minute))
	if err != nil || n != 4 {
		t.Fatalf("%d %v", n, err)
	}
	spans, _ := b.ListUnassignedSleepSpans(ctx, "d", time.Time{}, time.Time{})
	if len(spans) != 2 || spans[0].Count != 1 || spans[1].Count != 1 || !slices.Equal(slHRs(t, b, 5), []int{9}) {
		t.Fatalf("%+v", spans)
	}
	// An hour that starts at the cutoff has nothing before it.
	if n, err := b.PurgeUnassignedSleep(ctx, sleepT0.Add(2*time.Hour)); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
}

func TestParallelSleepUploadsAndClaimsKeepOneCopyWithOneOwner(t *testing.T) {
	ctx := context.Background()
	var b *BodyStore = openBodyFile(t, filepath.Join(t.TempDir(), "body.db"), WithCipher(cipherWith(t, 7)))
	if os.Getenv("DEXAFIX_TEST_POSTGRES_DSN") != "" {
		b = newStore(t).BodyStore // the server that lets two transactions read the same row
	}
	for round := range 5 {
		dev := "device:" + string(rune('a'+round))
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := b.PutSleep(ctx, dev, 0, []models.SleepMinute{slMin(0, false, 1)}, []models.SleepRecord{slRec("r", 0, `{}`)}); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		won := make(chan int64, 4)
		for u := range int64(4) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := b.ClaimSleep(ctx, dev, sleepT0, sleepT0.Add(time.Hour), 10+u)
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
		var hours, recs int
		if err := b.db.NewRaw(`SELECT COUNT(*) FROM sleep_hours WHERE device_ref = ?`, dev).Scan(ctx, &hours); err != nil {
			t.Fatal(err)
		}
		if err := b.db.NewRaw(`SELECT COUNT(*) FROM sleep_records WHERE device_ref = ?`, dev).Scan(ctx, &recs); err != nil {
			t.Fatal(err)
		}
		if hours != 1 || recs != 1 {
			t.Fatalf("round %d: %d hours, %d records", round, hours, recs)
		}
	}
}

// Whatever the database refuses, a sleep method has to say so. The seed holds unassigned and owned
// data of the same hours, so that every statement of a move, split or delete is sent.
func TestEverySleepMethodReportsADatabaseFailure(t *testing.T) {
	seed := func(t *testing.T, s *Store) int64 {
		b := s.BodyStore
		slPut(t, b, "d", 0, []models.SleepMinute{slMin(0, false, 1), slMin(time.Minute, false, 2), slMin(time.Hour, false, 3)}, slRec("u", 0, `{"v":1}`))
		slPut(t, b, "d", 5, []models.SleepMinute{slMin(2*time.Minute, false, 4)}, slRec("o", 0, `{"v":1}`))
		return 5
	}
	from, to := sleepT0.Add(time.Minute), sleepT0.Add(2*time.Hour)
	old := sleepPurgeBatch
	sleepPurgeBatch = 1
	t.Cleanup(func() { sleepPurgeBatch = old })
	for name, op := range map[string]func(context.Context, *Store, int64) error{
		"put": func(c context.Context, s *Store, u int64) error {
			// unassigned minutes move to the user (one hour is emptied), owned ones change, new ones
			// are added, and records are inserted and updated
			return e1(s.PutSleep(c, "d", u, []models.SleepMinute{slMin(0, false, 1), slMin(2*time.Minute, false, 8), slMin(time.Hour, false, 3), slMin(5*time.Hour, false, 9)},
				[]models.SleepRecord{slRec("u", 0, `{"v":2}`), slRec("new", 0, `{}`)}))
		},
		"minutes": func(c context.Context, s *Store, u int64) error { return e1(s.ListSleepMinutes(c, u, from, to)) },
		"records": func(c context.Context, s *Store, u int64) error { return e1(s.ListSleepRecords(c, u, sleepT0, to)) },
		"last":    func(c context.Context, s *Store, u int64) error { return e1(s.LastSleep(c, u)) },
		"spans": func(c context.Context, s *Store, _ int64) error {
			return e1(s.ListUnassignedSleepSpans(c, "d", from, to))
		},
		"claim": func(c context.Context, s *Store, u int64) error { return e1(s.ClaimSleep(c, "d", sleepT0, to, u)) },
		"claim part of an hour for a new user": func(c context.Context, s *Store, _ int64) error {
			return e1(s.ClaimSleep(c, "d", from, to, 6))
		},
		"delete": func(c context.Context, s *Store, _ int64) error { return e1(s.DeleteUnassignedSleep(c, "d", from, to)) },
		"delete all": func(c context.Context, s *Store, _ int64) error {
			return e1(s.DeleteUnassignedSleep(c, "d", sleepT0, to))
		},
		"purge": func(c context.Context, s *Store, _ int64) error {
			return e1(s.PurgeUnassignedSleep(c, sleepT0.Add(time.Minute)))
		},
		"purge all": func(c context.Context, s *Store, _ int64) error { return e1(s.PurgeUnassignedSleep(c, to)) },
	} {
		t.Run(name, func(t *testing.T) {
			if n := failEveryStatement(t, nil, seed, op); n == 0 {
				t.Fatal("the operation sent no statement")
			}
		})
	}
}

func TestADamagedSleepRowIsReportedAndNeverRewritten(t *testing.T) {
	ctx := context.Background()
	from, to := sleepT0, sleepT0.Add(2*time.Hour)
	for name, data := range map[string]string{"sealed with an unknown key": unknownKeyValue, "not JSON": "x"} {
		for _, table := range []string{"sleep_hours", "sleep_records"} {
			t.Run(name+" in "+table, func(t *testing.T) {
				b := openBodyFile(t, filepath.Join(t.TempDir(), "body.db"), WithCipher(cipherWith(t, 1)))
				slPut(t, b, "d", 0, []models.SleepMinute{slMin(time.Minute, false, 1)}, slRec("u", 0, `{}`))
				slPut(t, b, "d", 5, []models.SleepMinute{slMin(2*time.Minute, false, 2)}, slRec("o", 0, `{}`))
				if _, err := b.db.ExecContext(ctx, `UPDATE `+table+` SET data = ?`, data); err != nil {
					t.Fatal(err)
				}
				ops := map[string]func() error{}
				if table == "sleep_hours" {
					ops["minutes"] = func() error { return e1(b.ListSleepMinutes(ctx, 5, from, to)) }
					ops["last"] = func() error { return e1(b.LastSleep(ctx, 5)) }
					ops["spans"] = func() error { return e1(b.ListUnassignedSleepSpans(ctx, "d", from, to)) }
					ops["put"] = func() error { return e1(b.PutSleep(ctx, "d", 5, []models.SleepMinute{slMin(0, false, 3)}, nil)) }
					ops["claim"] = func() error { return e1(b.ClaimSleep(ctx, "d", from, to, 5)) }
					ops["delete"] = func() error { return e1(b.DeleteUnassignedSleep(ctx, "d", from, to)) }
					ops["purge"] = func() error { return e1(b.PurgeUnassignedSleep(ctx, to)) }
				} else if data == unknownKeyValue { // a record's document is opaque: only the seal can be wrong
					ops["records"] = func() error { return e1(b.ListSleepRecords(ctx, 5, from, to)) }
					ops["put"] = func() error { return e1(b.PutSleep(ctx, "d", 5, nil, []models.SleepRecord{slRec("o", 0, `{}`)})) }
					ops["claim"] = func() error { return e1(b.ClaimSleep(ctx, "d", from, to, 5)) }
				}
				for op, run := range ops {
					if err := run(); err == nil || errors.Is(err, store.ErrNotFound) {
						t.Errorf("%s: %v", op, err)
					}
				}
				var damaged int
				if err := b.db.NewRaw(`SELECT COUNT(*) FROM `+table+` WHERE data = ?`, data).Scan(ctx, &damaged); err != nil || damaged != 2 {
					t.Errorf("rows rewritten: %d left, %v", damaged, err)
				}
			})
		}
	}
	t.Run("a damaged target hour stops a claim", func(t *testing.T) {
		b := openBodyFile(t, filepath.Join(t.TempDir(), "body.db"), WithCipher(cipherWith(t, 1)))
		slPut(t, b, "d", 0, []models.SleepMinute{slMin(time.Minute, false, 1)})
		slPut(t, b, "d", 5, []models.SleepMinute{slMin(2*time.Minute, false, 2)})
		if _, err := b.db.ExecContext(ctx, `UPDATE sleep_hours SET data = ? WHERE user_id = 5`, unknownKeyValue); err != nil {
			t.Fatal(err)
		}
		if _, err := b.ClaimSleep(ctx, "d", from, to, 5); err == nil {
			t.Fatal("claimed into a damaged hour")
		}
	})
}

const slData = `SELECT data FROM sleep_hours UNION ALL SELECT data FROM sleep_records`

func slSealed(t *testing.T, b *BodyStore) []string {
	t.Helper()
	var out []string
	if err := b.db.NewRaw(slData).Scan(context.Background(), &out); err != nil || len(out) != 2 {
		t.Fatalf("%v %v", out, err)
	}
	return out
}

// Sleep data alone is enough to tell a wrong key; written without a key it is encrypted when one
// arrives, and a rotation re-encrypts it.
func TestSleepDataIsEncryptedAndFollowsARekey(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "body.db")
	plain := openBodyFile(t, path)
	slPut(t, plain, "d", 5, []models.SleepMinute{slMin(0, false, 612)}, slRec("a", 0, `{"secret":1}`))
	plain.Close()

	keyed := openBodyFile(t, path, WithCipher(cipherWith(t, 7)))
	before := slSealed(t, keyed)
	for _, v := range before {
		if !strings.HasPrefix(v, encV2) || strings.Contains(v, "secret") || strings.Contains(v, "612") {
			t.Fatalf("not encrypted: %q", v)
		}
	}
	keyed.Close()
	for _, only := range []string{"sleep_hours", "sleep_records"} {
		t.Run("a wrong key with only "+only, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "o.db")
			b := openBodyFile(t, p, WithCipher(cipherWith(t, 7)))
			if only == "sleep_hours" {
				slPut(t, b, "d", 5, []models.SleepMinute{slMin(0, false, 1)})
			} else {
				slPut(t, b, "d", 5, nil, slRec("a", 0, `{}`))
			}
			if _, err := b.db.ExecContext(ctx, `DELETE FROM body_meta`); err != nil {
				t.Fatal(err)
			}
			b.Close()
			if has, err := HasEncryptedBodyValues(ctx, DriverSQLite, "file:"+p); err != nil || !has {
				t.Fatalf("%v %v", has, err)
			}
			if _, err := OpenBody(ctx, DriverSQLite, "file:"+p, WithCipher(cipherWith(t, 8))); err == nil || !strings.Contains(err.Error(), "does not match") {
				t.Fatalf("wrong key: %v", err)
			}
		})
	}

	rot := openBodyFile(t, path, WithCipher(cipherWith(t, 8, 7)))
	if dry, err := rot.Rekey(ctx, true); err != nil || dry.Changed != 2 || !slices.Equal(slSealed(t, rot), before) {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if done, err := rot.Rekey(ctx, false); err != nil || done.Changed != 2 {
		t.Fatalf("rekey: %+v %v", done, err)
	}
	if again, err := rot.Rekey(ctx, false); err != nil || again.Changed != 0 || again.Current != 2 {
		t.Fatalf("again: %+v %v", again, err)
	}
	rot.Close()
	only := openBodyFile(t, path, WithCipher(cipherWith(t, 8)))
	rs, err := only.ListSleepRecords(ctx, 5, time.Time{}, time.Time{})
	if err != nil || len(rs) != 1 || string(rs[0].Raw) != `{"secret":1}` || !slices.Equal(slHRs(t, only, 5), []int{612}) {
		t.Fatalf("after rotation: %+v %v", rs, err)
	}
}

func TestSleepRowsThatCannotBeEncryptedOrRekeyedStopTheStartAndTheRekey(t *testing.T) {
	ctx := context.Background()
	for _, table := range []string{"sleep_hours", "sleep_records"} {
		t.Run(table, func(t *testing.T) {
			dsn := fileDSN(t)
			b, err := OpenBody(ctx, DriverSQLite, dsn)
			if err != nil {
				t.Fatal(err)
			}
			slPut(t, b, "d", 5, []models.SleepMinute{slMin(0, false, 1)}, slRec("a", 0, `{}`))
			b.Close()
			refuseWrites(t, dsn, "UPDATE", table)
			if _, err := OpenBody(ctx, DriverSQLite, dsn, WithCipher(testCipher(t, 1))); err == nil || !strings.Contains(err.Error(), "encrypt existing data") {
				t.Fatalf("got %v", err)
			}

			path := filepath.Join(t.TempDir(), "body.db")
			old := openBodyFile(t, path, WithCipher(cipherWith(t, 1)))
			slPut(t, old, "d", 5, []models.SleepMinute{slMin(0, false, 1)}, slRec("a", 0, `{}`))
			old.Close()
			refuseWrites(t, "file:"+path, "UPDATE", table)
			rot := openBodyFile(t, path, WithCipher(cipherWith(t, 2, 1)))
			if _, err := rot.Rekey(ctx, false); err == nil || !strings.Contains(err.Error(), "writes refused") {
				t.Fatalf("rekey: %v", err)
			}
			if _, err := rot.db.ExecContext(ctx, `UPDATE `+table+` SET data = 'x'`); err == nil {
				t.Fatal("the trigger is gone")
			}
		})
		t.Run(table+" that no key opens", func(t *testing.T) {
			b := openBodyFile(t, filepath.Join(t.TempDir(), "body.db"), WithCipher(cipherWith(t, 1)))
			slPut(t, b, "d", 5, []models.SleepMinute{slMin(0, false, 1)}, slRec("a", 0, `{}`))
			if _, err := b.db.ExecContext(ctx, `UPDATE `+table+` SET data = ?`, unknownKeyValue); err != nil {
				t.Fatal(err)
			}
			if _, err := b.Rekey(ctx, true); err == nil || !strings.Contains(err.Error(), "sleep") {
				t.Fatalf("rekey: %v", err)
			}
		})
	}
}

// The migration takes a database of the version before with its data, and goes down again.
func TestTheSleepMigrationGoesUpAndDown(t *testing.T) {
	ctx := context.Background()
	b := newStore(t).BodyStore
	if _, err := b.provider().DownTo(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := b.PutSleep(ctx, "d", 5, []models.SleepMinute{slMin(0, false, 1)}, nil); err == nil {
		t.Fatal("the tables are still there")
	}
	w := 80.0
	if _, err := b.db.ExecContext(ctx, `INSERT INTO body_user_state (user_id, data_version) VALUES (5, 3)`); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	slPut(t, b, "d", 5, []models.SleepMinute{slMin(0, false, 1)})
	if v, err := b.BodyVersion(ctx, 5); err != nil || v != 4 {
		t.Fatalf("version %d %v (weight %v)", v, err, w)
	}
}

func TestSleepDataFollowsCopyDeletionAndTheListOfUsers(t *testing.T) {
	ctx := context.Background()
	src := openFile(t, filepath.Join(t.TempDir(), "src.db"), WithCipher(testCipher(t, 1)))
	dst := newStore(t)
	dst.cipher, dst.BodyStore.cipher = src.cipher, src.BodyStore.cipher
	slPut(t, src.BodyStore, "d", 5, []models.SleepMinute{slMin(0, false, 1)}, slRec("a", 0, `{}`))
	slPut(t, src.BodyStore, "d", 0, []models.SleepMinute{slMin(time.Minute, false, 2)}, slRec("n", 0, `{}`))
	if _, err := Copy(ctx, src, dst); err != nil {
		t.Fatal(err)
	}
	spans, err := dst.ListUnassignedSleepSpans(ctx, "d", time.Time{}, time.Time{})
	if err != nil || len(spans) != 1 || !slices.Equal(slHRs(t, dst.BodyStore, 5), []int{1}) {
		t.Fatalf("%+v %v", spans, err)
	}
	// New rows after the copy get fresh ids.
	slPut(t, dst.BodyStore, "e", 0, []models.SleepMinute{slMin(0, false, 3)}, slRec("z", 0, `{}`))
	// Only sleep data, no change counter: still a user with body data.
	if _, err := dst.db.ExecContext(ctx, `DELETE FROM body_user_state`); err != nil {
		t.Fatal(err)
	}
	if ids, err := dst.BodyUserIDs(ctx); err != nil || !slices.Equal(ids, []int64{5}) {
		t.Fatalf("%v %v", ids, err)
	}
	for _, id := range []int64{0, 5} {
		if err := dst.DeleteUserBodyData(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if ids, _ := dst.BodyUserIDs(ctx); len(ids) != 0 {
		t.Fatalf("left: %v", ids)
	}
	if spans, _ := dst.ListUnassignedSleepSpans(ctx, "d", time.Time{}, time.Time{}); len(spans) != 1 {
		t.Fatalf("deleting user 0 took the unassigned data: %+v", spans)
	}
}

func TestSleepWindowsCountOnlyTheMinutesInsideThem(t *testing.T) {
	ctx := context.Background()
	b := newStore(t).BodyStore
	if n := slPut(t, b, "d", 5, nil); n != (store.SleepCounts{}) {
		t.Fatalf("an empty upload: %+v", n)
	}
	slPut(t, b, "d", 5, []models.SleepMinute{slMin(0, false, 1), slMin(10*time.Minute, false, 2), slMin(20*time.Minute, false, 3)})
	slPut(t, b, "d", 0, []models.SleepMinute{slMin(time.Minute, false, 4), slMin(30*time.Minute, false, 5)})
	from, to := sleepT0.Add(5*time.Minute), sleepT0.Add(15*time.Minute)
	ms, err := b.ListSleepMinutes(ctx, 5, from, to)
	if err != nil || len(ms) != 1 || *ms[0].HRTenths != 2 {
		t.Fatalf("%+v %v", ms, err)
	}
	// An hour with unassigned minutes, but none in the window: no span, and nothing to claim or delete.
	spans, err := b.ListUnassignedSleepSpans(ctx, "d", from, to)
	if err != nil || len(spans) != 0 {
		t.Fatalf("%+v %v", spans, err)
	}
	if _, err := b.ClaimSleep(ctx, "d", from, to, 5); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("claim: %v", err)
	}
	if n, err := b.DeleteUnassignedSleep(ctx, "d", from, to); err != nil || n != (store.SleepCounts{}) {
		t.Fatalf("delete: %+v %v", n, err)
	}
}

// Sleep writes take an advisory lock on PostgreSQL; one that cannot get it in time fails instead of
// going on without it.
func TestSleepWritesGiveUpWhenTheLockIsHeld(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if s.driver != DriverPostgres {
		t.Skip("PostgreSQL only")
	}
	holder, err := pgx.Connect(ctx, os.Getenv("DEXAFIX_TEST_POSTGRES_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { holder.Close(ctx) })
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_lock($1)", sleepLockKey); err != nil {
		t.Fatal(err)
	}
	from, to := sleepT0, sleepT0.Add(time.Hour)
	for name, op := range map[string]func(context.Context) error{
		"put": func(c context.Context) error {
			return e1(s.PutSleep(c, "d", 5, []models.SleepMinute{slMin(0, false, 1)}, nil))
		},
		"claim":  func(c context.Context) error { return e1(s.ClaimSleep(c, "d", from, to, 5)) },
		"delete": func(c context.Context) error { return e1(s.DeleteUnassignedSleep(c, "d", from, to)) },
		"purge":  func(c context.Context) error { return e1(s.PurgeUnassignedSleep(c, to)) },
	} {
		short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
		if err := op(short); err == nil {
			t.Errorf("%s went on without the lock", name)
		}
		cancel()
	}
}

func TestAResendWithTimesFinerThanTheDatabaseKeepsChangesNothing(t *testing.T) {
	b := newStore(t).BodyStore
	rec := slRec("fine", 123456789*time.Nanosecond, `{}`)
	slPut(t, b, "d", 5, nil, rec)
	if n := slPut(t, b, "d", 5, nil, rec); n != (store.SleepCounts{}) {
		t.Fatalf("resend: %+v", n)
	}
}
