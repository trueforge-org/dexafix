package yowstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect"
)

type firmwareRow struct {
	bun.BaseModel `bun:"table:yow_firmware"`

	SHA256    string    `bun:"sha256,pk"`
	Model     string    `bun:"model"`
	Version   int       `bun:"version"`
	Kind      string    `bun:"kind"`
	Origin    string    `bun:"origin"`
	Verified  string    `bun:"verified"`
	Size      int64     `bun:"size"`
	SourceURL string    `bun:"source_url"`
	StoredAt  time.Time `bun:"stored_at"`
	StoredBy  int64     `bun:"stored_by"`
	Data      []byte    `bun:"data"`
}

func (r *firmwareRow) firmware() Firmware {
	return Firmware{SHA256: r.SHA256, Model: r.Model, Version: r.Version, Kind: r.Kind, Origin: r.Origin, Verified: r.Verified,
		Size: r.Size, SourceURL: r.SourceURL, StoredAt: utc(r.StoredAt), StoredBy: r.StoredBy, Data: r.Data}
}

func firmwareHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func validFirmware(f Firmware) bool {
	switch f.Kind {
	case FirmwareStock, FirmwarePatched:
	default:
		return false
	}
	switch f.Origin {
	case OriginRecipe, OriginBridge, OriginLookup, OriginURL, OriginCatalogue, OriginPatch, OriginCustom, OriginUpload:
	default:
		return false
	}
	switch f.Verified {
	case VerifiedPinned, VerifiedSHA1, VerifiedNone:
	default:
		return false
	}
	return f.Model != "" && len(f.Data) > 0 && len(f.Data) <= MaxFirmwareBytes
}

func (s *SQL) PutFirmware(ctx context.Context, f Firmware) error {
	if !validFirmware(f) {
		return ErrBadFirmware
	}
	if firmwareHash(f.Data) != f.SHA256 {
		return ErrFirmwareHash
	}
	row := &firmwareRow{SHA256: f.SHA256, Model: f.Model, Version: f.Version, Kind: f.Kind, Origin: f.Origin,
		Verified: f.Verified, Size: int64(len(f.Data)), SourceURL: f.SourceURL, StoredAt: utc(f.StoredAt),
		StoredBy: f.StoredBy, Data: f.Data}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// The limits are over all rows, so one writer at a time. SQLite has one by itself once the
		// transaction has written, which the update below does.
		if s.db.Dialect().Name() == dialect.PG {
			if _, err := tx.ExecContext(ctx, "LOCK TABLE yow_firmware IN SHARE ROW EXCLUSIVE MODE"); err != nil {
				return err
			}
		}
		res, err := tx.NewUpdate().Model(row).Column("stored_at").WherePK().Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			return nil
		}
		var n, total int64
		if err := tx.NewSelect().Model((*firmwareRow)(nil)).ColumnExpr("COUNT(*), COALESCE(SUM(size), 0)").Scan(ctx, &n, &total); err != nil {
			return err
		}
		if n >= MaxFirmwareImages || total+row.Size > MaxFirmwareTotal {
			return ErrFirmwareFull
		}
		_, err = tx.NewInsert().Model(row).Exec(ctx)
		return err
	})
}

func (s *SQL) Firmware(ctx context.Context, sha string) (Firmware, error) {
	var r firmwareRow
	if err := s.db.NewSelect().Model(&r).Where("sha256 = ?", sha).Scan(ctx); err != nil {
		return Firmware{}, notFound(err)
	}
	if firmwareHash(r.Data) != r.SHA256 {
		return Firmware{}, ErrFirmwareHash
	}
	return r.firmware(), nil
}

func (s *SQL) ListFirmware(ctx context.Context) ([]Firmware, error) {
	var rows []firmwareRow
	if err := s.db.NewSelect().Model(&rows).ExcludeColumn("data").OrderExpr("model, version, sha256").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]Firmware, len(rows))
	for i := range rows {
		out[i] = rows[i].firmware()
	}
	return out, nil
}

func (s *SQL) DeleteFirmware(ctx context.Context, sha string) error {
	return one(s.db.NewDelete().Model((*firmwareRow)(nil)).Where("sha256 = ?", sha).Exec(ctx))
}

func (s *SQL) PurgeFirmware(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.NewDelete().Model((*firmwareRow)(nil)).Where("stored_at < ?", utc(before)).Exec(ctx)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
