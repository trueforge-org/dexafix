package yowstore

import (
	"context"
	"time"

	"github.com/uptrace/bun"
)

// ScaleObservation is one successful identity probe during intentional setup, independent of enrolment.
type ScaleObservation struct {
	bun.BaseModel `bun:"table:yow_scale_observations,alias:o"`

	ID         int64 `bun:",pk,autoincrement"`
	FinderID   *int64
	Finder     string `bun:",scanonly"`
	ObservedAt time.Time
	Model      string
	Name       string
	MAC        string
	Secret     string
	Firmware   *uint32
	Hardware   *uint32
	Bootloader *uint32
	Rescue     *uint32
	Transport  string
	Supported  *bool
}

const observationPageSize = 50

func (s *SQL) AddScaleObservation(ctx context.Context, o ScaleObservation) error {
	o.ObservedAt = o.ObservedAt.UTC()
	_, err := s.db.NewInsert().Model(&o).Exec(ctx)
	return err
}

func (s *SQL) ScaleObservations(ctx context.Context, before int64) ([]ScaleObservation, int64, error) {
	rows := []ScaleObservation{}
	q := s.db.NewSelect().Model(&rows).ColumnExpr("o.*").
		ColumnExpr("COALESCE(u.username, '') AS finder").
		Join("LEFT JOIN users AS u ON u.id = o.finder_id AND u.profile_household_id IS NULL").
		OrderExpr("o.id DESC").Limit(observationPageSize + 1)
	if before > 0 {
		q.Where("o.id < ?", before)
	}
	if err := q.Scan(ctx); err != nil {
		return nil, 0, err
	}
	if len(rows) > observationPageSize {
		rows = rows[:observationPageSize]
		return rows, rows[len(rows)-1].ID, nil
	}
	return rows, 0, nil
}
