package sqlstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// A token from before the scopes stays a full one. On the way down the tokens of the phone app are
// removed, so that none comes back as a full token.
func TestMigrationToTokenScopesKeepsOldTokensFull(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if _, err := s.MigrateTo(ctx, 16); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := s.db.ExecContext(ctx, "INSERT INTO users (id, username, created_at) VALUES (51, 'old', ?)", now); err != nil {
		t.Fatalf("insert at version 16: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO access_tokens (user_id, name, prefix, token_hash, created_at) VALUES (51, 'script', 'dxf_old', 'old-hash', ?)", now); err != nil {
		t.Fatalf("insert at version 16: %v", err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	u, old, err := s.UserByTokenHash(ctx, "old-hash")
	if err != nil || u.ID != 51 || old.Scope != "" || old.ID == 0 {
		t.Fatalf("after the upgrade: %+v %+v %v", u, old, err)
	}
	app := models.AccessToken{UserID: 51, Name: "phone", Prefix: "dxf_app", Hash: "app-hash", Scope: models.ScopeApp}
	if err := s.CreateAccessToken(ctx, &app); err != nil {
		t.Fatal(err)
	}
	if _, tok, err := s.UserByTokenHash(ctx, "app-hash"); err != nil || tok.Scope != models.ScopeApp || tok.ID != app.ID {
		t.Fatalf("the phone's token: %+v %v", tok, err)
	}
	if _, err := s.MigrateTo(ctx, 16); err != nil {
		t.Fatalf("down: %v", err)
	}
	var names []string
	if err := s.db.NewSelect().Table("access_tokens").Column("name").Scan(ctx, &names); err != nil || len(names) != 1 || names[0] != "script" {
		t.Fatalf("after the way down: %v %v", names, err)
	}
	if _, err := s.db.ExecContext(ctx, "SELECT scope FROM access_tokens"); err == nil {
		t.Fatal("the column is still there after the way down")
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

func TestCopyCarriesTheScopeOfATokenWithIt(t *testing.T) {
	ctx := context.Background()
	src := newStore(t)
	u, err := src.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := src.CreateAccessToken(ctx, &models.AccessToken{UserID: u.ID, Name: "phone", Prefix: "dxf_app", Hash: "app-hash", Scope: models.ScopeApp}); err != nil {
		t.Fatal(err)
	}
	dst, err := Open(ctx, DriverSQLite, "file:"+filepath.Join(t.TempDir(), "copy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { dst.Close() })
	if _, err := Copy(ctx, src, dst); err != nil {
		t.Fatal(err)
	}
	if _, tok, err := dst.UserByTokenHash(ctx, "app-hash"); err != nil || tok.Scope != models.ScopeApp {
		t.Fatalf("the copy: %+v %v", tok, err)
	}
}
