package sqlstore

import (
	"context"
	"fmt"
	"strings"

	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
)

// sourceWithings is the source whose raw groups carry the metadata the upgrade reads back.
const sourceWithings = "withings"

// upgradeMeasurements brings what earlier versions stored in step with the current layout, once per
// start and without doing anything when there is nothing to do:
//
//   - values kept under a key that has a name now (withings_type_158, fat_mass_segment_p12) move to
//     it (models.CanonicalMeasureKey);
//   - a Withings measurement that has no device and metadata gets them from its raw group, read by
//     the same code the worker uses (models.ParseWithingsGroup);
//   - a Withings scale reading that has no device gets the device and the algorithm of the
//     measurement it came from (same source and external id).
//
// Rows are only written when they change, so a second start writes nothing. A row that cannot be
// opened is left alone: it fails when it is read, as it did before. The change counter of a user
// whose rows changed goes up, so cached estimates are made again.
func (b *BodyStore) upgradeMeasurements(ctx context.Context) error {
	return b.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var rows []measurementRow
		if err := tx.NewSelect().Model(&rows).Scan(ctx); err != nil {
			return err
		}
		type ref struct {
			user       int64
			externalID string
		}
		origin := map[ref]models.Measurement{}
		touched := map[int64]bool{}
		for i := range rows {
			r := &rows[i]
			old := r.Data
			if b.cipher == nil && strings.HasPrefix(old, encPrefix) {
				continue
			}
			m, err := b.measurementModel(r)
			if err != nil {
				continue
			}
			if r.Source == sourceWithings {
				origin[ref{r.UserID, r.ExternalID}] = m
			}
			if !upgradeMeasurement(&m) {
				continue
			}
			if r.Source == sourceWithings {
				origin[ref{r.UserID, r.ExternalID}] = m
			}
			r.Vals = measurementValues{Values: m.Values, Meta: m.Meta, Device: m.Device, Timezone: m.Timezone, Attrib: m.Attrib, Raw: m.Raw}
			must.Do(b.sealMeasurement(r)) // cannot fail: the document was read from a row, so it is JSON
			if err := exactlyOne(ctx, tx.NewUpdate().Model((*measurementRow)(nil)).Set("row_uid = ?", r.RowUID).Set("data = ?", r.Data).
				Where("id = ?", r.ID).Where("data = ?", old), fmt.Sprintf("measurement %d", r.ID)); err != nil {
				return err
			}
			touched[r.UserID] = true
		}

		var scales []scaleRow
		if err := tx.NewSelect().Model(&scales).Where("source = ?", sourceWithings).Scan(ctx); err != nil {
			return err
		}
		for i := range scales {
			r := &scales[i]
			old := r.Data
			if r.ExternalID == nil || (b.cipher == nil && strings.HasPrefix(old, encPrefix)) {
				continue
			}
			from, ok := origin[ref{r.UserID, *r.ExternalID}]
			if !ok || from.Device == nil {
				continue
			}
			if err := b.openScale(r); err != nil || r.Vals.Device != nil {
				continue
			}
			r.Vals.Device = from.Device
			if m, ok := from.Meta["weight_kg"]; ok {
				r.Vals.Meta = &m
			}
			must.Do(b.sealScale(r)) // cannot fail, like the measurement above
			if err := exactlyOne(ctx, tx.NewUpdate().Model((*scaleRow)(nil)).Set("row_uid = ?", r.RowUID).Set("data = ?", r.Data).
				Where("id = ?", r.ID).Where("data = ?", old), fmt.Sprintf("scale reading %d", r.ID)); err != nil {
				return err
			}
			touched[r.UserID] = true
		}
		for user := range touched {
			if err := bumpBodyVersion(ctx, tx, user); err != nil {
				return err
			}
		}
		return nil
	})
}

// upgradeMeasurement renames the keys of m that have a new name and fills in the metadata a Withings
// measurement lacks from its raw group. It reports whether it changed anything.
func upgradeMeasurement(m *models.Measurement) bool {
	changed := false
	for key := range m.Values {
		now, ok := models.CanonicalMeasureKey(key)
		if !ok {
			continue
		}
		if _, taken := m.Values[now]; !taken {
			m.Values[now] = m.Values[key]
		}
		delete(m.Values, key)
		if meta, has := m.Meta[key]; has {
			if _, taken := m.Meta[now]; !taken {
				m.Meta[now] = meta
			}
			delete(m.Meta, key)
		}
		changed = true
	}
	if m.Source != sourceWithings || len(m.Raw) == 0 || m.Device != nil || m.Meta != nil || m.Timezone != "" || m.Attrib != 0 {
		return changed
	}
	info, err := models.ParseWithingsGroup(m.Raw)
	if err != nil {
		return changed
	}
	for key, meta := range info.Meta {
		if _, ok := m.Values[key]; !ok {
			continue
		}
		if m.Meta == nil {
			m.Meta = map[string]models.ValueMeta{}
		}
		m.Meta[key] = meta
	}
	if info.Device != nil || m.Meta != nil || info.Timezone != "" || info.Attrib != 0 {
		m.Device, m.Timezone, m.Attrib = info.Device, info.Timezone, info.Attrib
		changed = true
	}
	return changed
}
