package sqlstore

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// A body database that holds nothing but a series: written without a key it is encrypted when a key
// arrives (and then HasEncryptedBodyValues finds it), and a key rotation re-encrypts it, after a dry run
// that changes nothing.
func TestASeriesIsEncryptedWhenAKeyArrivesAndFollowsARekey(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "body.db")
	at := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)

	plain := openBodyFile(t, path)
	if n, err := plain.UpsertSeries(ctx, 1, []models.Series{ecgSeries("a", at, 1, 2, 3)}); err != nil || n != 1 {
		t.Fatalf("upsert = %d, %v", n, err)
	}
	if raw := rawBody(t, plain, `SELECT data FROM series`); strings.HasPrefix(raw, encPrefix) {
		t.Fatalf("without a key: %q", raw)
	}
	plain.Close()
	if has, err := HasEncryptedBodyValues(ctx, DriverSQLite, "file:"+path); err != nil || has {
		t.Fatalf("HasEncryptedBodyValues without a key = %v, %v", has, err)
	}

	keyed := openBodyFile(t, path, WithCipher(cipherWith(t, 7)))
	before := rawBody(t, keyed, `SELECT data FROM series`)
	if !strings.HasPrefix(before, encV2) {
		t.Fatalf("not encrypted after a key arrived: %q", before)
	}
	keyed.Close()
	if has, err := HasEncryptedBodyValues(ctx, DriverSQLite, "file:"+path); err != nil || !has {
		t.Fatalf("HasEncryptedBodyValues = %v, %v", has, err)
	}

	rot := openBodyFile(t, path, WithCipher(cipherWith(t, 8, 7)))
	if dry, err := rot.Rekey(ctx, true); err != nil || dry.Changed != 1 {
		t.Fatalf("dry run: %+v, %v", dry, err)
	}
	if rawBody(t, rot, `SELECT data FROM series`) != before {
		t.Fatal("a dry run changed the series")
	}
	if done, err := rot.Rekey(ctx, false); err != nil || done.Changed != 1 {
		t.Fatalf("rekey: %+v, %v", done, err)
	}
	if rawBody(t, rot, `SELECT data FROM series`) == before {
		t.Error("the series was not re-encrypted")
	}
	if again, err := rot.Rekey(ctx, false); err != nil || again.Changed != 0 {
		t.Errorf("second rekey: %+v, %v", again, err)
	}
	rot.Close()
	only := openBodyFile(t, path, WithCipher(cipherWith(t, 8)))
	if got, _, err := only.ListSeriesPage(ctx, 1, models.SeriesECG, store.ListFilter{}); err != nil || len(got) != 1 || got[0].N != 3 {
		t.Fatalf("after rotation: %+v, %v", got, err)
	}
}
