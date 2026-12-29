package matstore

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

// SQL implements Store with bun on the database of the main store.
type SQL struct {
	db     bun.IDB
	sealer sqlstore.Sealer
}

var _ Store = (*SQL)(nil)

// NewSQL returns the store on db. The domain's migrations must have been applied (register
// Options() when opening the main store, then pass its DB() and Sealer()).
func NewSQL(db *bun.DB, sealer sqlstore.Sealer) *SQL { return &SQL{db: db, sealer: sealer} }

type deviceRow struct {
	bun.BaseModel `bun:"table:wsm02_devices"`

	DeviceID      int64     `bun:"device_id,pk"`
	MAC           string    `bun:"mac"`
	Secret        string    `bun:"secret"`
	AccountSecret string    `bun:"account_secret"`
	Firmware      int       `bun:"firmware"`
	Bootloader    int       `bun:"bootloader"`
	GATTLayout    string    `bun:"gatt_layout"`
	State         string    `bun:"state"`
	Settings      string    `bun:"settings"`
	LastSecure    bool      `bun:"last_secure"`
	LastWireID    int       `bun:"last_wire_id"` // only SetSleeper changes it
	LastUploadAt  time.Time `bun:"last_upload_at,nullzero"`
	CreatedAt     time.Time `bun:"created_at"`
	UpdatedAt     time.Time `bun:"updated_at"`
}

type sleeperRow struct {
	bun.BaseModel `bun:"table:wsm02_sleepers"`

	DeviceID   int64     `bun:"device_id,pk"`
	WireID     int       `bun:"wire_id,pk"`
	UserID     int64     `bun:"user_id"`
	ValidFrom  time.Time `bun:"valid_from"`
	ValidUntil time.Time `bun:"valid_until,nullzero"`
}

func utc(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return t.UTC()
}

func (s *SQL) seal(sealCtx, v string) string {
	if v == "" {
		return ""
	}
	return s.sealer.Seal(sealCtx, v)
}

func (s *SQL) open(sealCtx, v string) (string, error) {
	if v == "" {
		return "", nil
	}
	return s.sealer.Open(sealCtx, v)
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// one turns "no row changed" into ErrNotFound.
func one(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	return nil
}

func (r *deviceRow) device() Device {
	return Device{DeviceID: r.DeviceID, MAC: r.MAC, Secret: r.Secret, AccountSecret: r.AccountSecret,
		Firmware: r.Firmware, Bootloader: r.Bootloader, GATTLayout: r.GATTLayout, State: r.State,
		Settings: r.Settings, LastSecure: r.LastSecure, LastUploadAt: utc(r.LastUploadAt),
		CreatedAt: utc(r.CreatedAt), UpdatedAt: utc(r.UpdatedAt)}
}

func (s *SQL) openDevice(r *deviceRow) (Device, error) {
	var err error
	if r.Secret, err = s.open(secretContext(r.DeviceID), r.Secret); err != nil {
		return Device{}, err
	}
	if r.AccountSecret, err = s.open(accountSecretContext(r.DeviceID), r.AccountSecret); err != nil {
		return Device{}, err
	}
	return r.device(), nil
}

func (r *sleeperRow) sleeper() Sleeper {
	return Sleeper{DeviceID: r.DeviceID, WireID: r.WireID, UserID: r.UserID,
		ValidFrom: utc(r.ValidFrom), ValidUntil: utc(r.ValidUntil)}
}

func (s *SQL) AddDevice(ctx context.Context, d Device, at time.Time) error {
	if !ValidMAC(d.MAC) {
		return ErrBadMAC
	}
	if d.State == "" {
		d.State = StatePending
	}
	if d.State != StatePending && d.State != StateActive {
		return ErrBadState
	}
	exists, err := s.db.NewSelect().TableExpr("shared_devices").Where("id = ?", d.DeviceID).Exists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	row := deviceRow{DeviceID: d.DeviceID, MAC: d.MAC,
		Secret:        s.seal(secretContext(d.DeviceID), d.Secret),
		AccountSecret: s.seal(accountSecretContext(d.DeviceID), d.AccountSecret),
		Firmware:      d.Firmware, Bootloader: d.Bootloader, GATTLayout: d.GATTLayout, State: d.State,
		Settings: d.Settings, LastSecure: d.LastSecure, LastUploadAt: utc(d.LastUploadAt),
		CreatedAt: utc(at), UpdatedAt: utc(at)}
	if _, err := s.db.NewInsert().Model(&row).Exec(ctx); err != nil {
		// The unique constraints answer ErrDuplicate; anything else keeps its error.
		dup, qerr := s.db.NewSelect().Model((*deviceRow)(nil)).Where("mac = ? OR device_id = ?", d.MAC, d.DeviceID).Exists(ctx)
		if qerr == nil && dup {
			return ErrDuplicate
		}
		return err
	}
	return nil
}

func (s *SQL) deviceWhere(ctx context.Context, col string, v any) (Device, error) {
	var r deviceRow
	if err := s.db.NewSelect().Model(&r).Where(col+" = ?", v).Scan(ctx); err != nil {
		return Device{}, notFound(err)
	}
	return s.openDevice(&r)
}

func (s *SQL) DeviceByID(ctx context.Context, deviceID int64) (Device, error) {
	return s.deviceWhere(ctx, "device_id", deviceID)
}

func (s *SQL) DeviceByMAC(ctx context.Context, mac string) (Device, error) {
	return s.deviceWhere(ctx, "mac", mac)
}

func (s *SQL) ListDevices(ctx context.Context) ([]Device, error) {
	var rows []deviceRow
	if err := s.db.NewSelect().Model(&rows).ExcludeColumn("secret", "account_secret").OrderExpr("device_id").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]Device, len(rows))
	for i := range rows {
		out[i] = rows[i].device()
	}
	return out, nil
}

func (s *SQL) UpdateAfterLogin(ctx context.Context, deviceID int64, firmware int, lastSecure bool, at time.Time) error {
	return one(s.db.ExecContext(ctx, "UPDATE wsm02_devices SET firmware = ?, last_secure = ?, "+
		"state = CASE WHEN state = ? THEN ? ELSE state END, updated_at = ? WHERE device_id = ?",
		firmware, lastSecure, StatePending, StateActive, utc(at), deviceID))
}

func (s *SQL) MarkUpload(ctx context.Context, deviceID int64, at time.Time) error {
	return one(s.db.NewUpdate().Model((*deviceRow)(nil)).Set("last_upload_at = ?", utc(at)).Set("updated_at = ?", utc(at)).
		Where("device_id = ?", deviceID).Exec(ctx))
}

func (s *SQL) SetSettings(ctx context.Context, deviceID int64, settings string, at time.Time) error {
	return one(s.db.NewUpdate().Model((*deviceRow)(nil)).Set("settings = ?", settings).Set("updated_at = ?", utc(at)).
		Where("device_id = ?", deviceID).Exec(ctx))
}

func (s *SQL) SetAccountSecret(ctx context.Context, deviceID int64, accountSecret string, at time.Time) error {
	return one(s.db.NewUpdate().Model((*deviceRow)(nil)).
		Set("account_secret = ?", s.seal(accountSecretContext(deviceID), accountSecret)).Set("updated_at = ?", utc(at)).
		Where("device_id = ?", deviceID).Exec(ctx))
}

func (s *SQL) SetSleeper(ctx context.Context, deviceID, userID int64, at time.Time) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// Lock the mat's row: sleeper changes of one mat wait for each other, so the open row stays
		// one and the next wire id is taken once.
		if err := one(tx.ExecContext(ctx, "UPDATE wsm02_devices SET device_id = device_id WHERE device_id = ?", deviceID)); err != nil {
			return err
		}
		var open sleeperRow
		err := tx.NewSelect().Model(&open).Where("device_id = ?", deviceID).Where("valid_until IS NULL").Scan(ctx)
		switch {
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return err
		case err == nil:
			if userID != 0 && open.UserID == userID {
				return nil
			}
			if err := one(tx.NewUpdate().Model((*sleeperRow)(nil)).Set("valid_until = ?", utc(at)).
				Where("device_id = ?", deviceID).Where("wire_id = ?", open.WireID).Where("valid_until IS NULL").Exec(ctx)); err != nil {
				return err
			}
		}
		if userID == 0 {
			return nil
		}
		var last int
		if err := tx.NewSelect().Model((*deviceRow)(nil)).Column("last_wire_id").Where("device_id = ?", deviceID).Scan(ctx, &last); err != nil {
			return err
		}
		if _, err := tx.NewUpdate().Model((*deviceRow)(nil)).Set("last_wire_id = ?", last+1).Where("device_id = ?", deviceID).Exec(ctx); err != nil {
			return err
		}
		_, err = tx.NewInsert().Model(&sleeperRow{DeviceID: deviceID, WireID: last + 1, UserID: userID, ValidFrom: utc(at)}).Exec(ctx)
		return err
	})
}

func (s *SQL) Sleepers(ctx context.Context, deviceID int64) ([]Sleeper, error) {
	var rows []sleeperRow
	if err := s.db.NewSelect().Model(&rows).Where("device_id = ?", deviceID).OrderExpr("wire_id").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]Sleeper, len(rows))
	for i := range rows {
		out[i] = rows[i].sleeper()
	}
	return out, nil
}

func (s *SQL) SleeperAt(ctx context.Context, deviceID int64, wireID int) (Sleeper, error) {
	var r sleeperRow
	if err := s.db.NewSelect().Model(&r).Where("device_id = ?", deviceID).Where("wire_id = ?", wireID).Scan(ctx); err != nil {
		return Sleeper{}, notFound(err)
	}
	return r.sleeper(), nil
}

func (s *SQL) CloseSleepersOfUser(ctx context.Context, userID int64, deviceIDs []int64, at time.Time) error {
	if len(deviceIDs) == 0 {
		return nil
	}
	places := strings.TrimSuffix(strings.Repeat("?, ", len(deviceIDs)), ", ")
	args := make([]any, 0, len(deviceIDs)+2)
	args = append(args, utc(at), userID)
	for _, id := range deviceIDs {
		args = append(args, id)
	}
	_, err := s.db.ExecContext(ctx, "UPDATE wsm02_sleepers SET valid_until = ? WHERE user_id = ? AND valid_until IS NULL AND device_id IN ("+places+")", args...)
	return err
}

func (s *SQL) DeleteUser(ctx context.Context, userID int64) error {
	_, err := s.db.NewDelete().Model((*sleeperRow)(nil)).Where("user_id = ?", userID).Exec(ctx)
	return err
}
