package yowstore

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"time"

	"github.com/uptrace/bun"

	bridgerecord "github.com/trueforge-org/dexafix/pkg/yow/bridge/record"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

// SQL implements YOWStore with bun on the database of the main store.
type SQL struct {
	db     *bun.DB
	sealer sqlstore.Sealer
}

var _ YOWStore = (*SQL)(nil)

// NewSQL returns the store on db. The domain's migrations must have been applied (register
// Options() when opening the main store, then pass its DB() and Sealer()).
func NewSQL(db *bun.DB, sealer sqlstore.Sealer) *SQL { return &SQL{db: db, sealer: sealer} }

type scaleRow struct {
	bun.BaseModel `bun:"table:yow_scales"`

	DeviceID          int64     `bun:"device_id,pk"`
	MAC               string    `bun:"mac"`
	Model             string    `bun:"model"`
	Secret            string    `bun:"secret"`
	HardwareVersion   int       `bun:"hardware_version"`
	BootloaderVersion int       `bun:"bootloader_version"`
	FirmwareVersion   int       `bun:"firmware_version"`
	OwnerHost         string    `bun:"owner_host"`
	OwnerTransport    string    `bun:"owner_transport"`
	Captured          string    `bun:"captured"`
	CapturedAt        time.Time `bun:"captured_at,nullzero"`
	CaptureState      string    `bun:"capture_state"`
	CaptureError      string    `bun:"capture_error"`
}

type slotRow struct {
	bun.BaseModel `bun:"table:yow_slots"`

	DeviceID  int64  `bun:"device_id,pk"`
	YOWUserID int    `bun:"yow_user_id,pk"`
	UserID    int64  `bun:"user_id"`
	ShortName string `bun:"short_name"`
	Screens   string `bun:"screens"`
	BodyType  string `bun:"body_type"`
	Reference string `bun:"reference"`
	FMSent    string `bun:"fm_sent"`
}

type bridgeRow struct {
	bun.BaseModel `bun:"table:yow_bridges"`

	HelperID       string    `bun:"helper_id,pk"`
	CredentialHash string    `bun:"credential_hash"`
	UserID         int64     `bun:"user_id"`
	HouseholdID    int64     `bun:"household_id"`
	Kind           string    `bun:"kind"`
	SessionHash    string    `bun:"session_hash"`
	CreatedAt      time.Time `bun:"created_at"`
	ExpiresAt      time.Time `bun:"expires_at"`
	Revoked        bool      `bun:"revoked"`
	RunID          string    `bun:"run_id"`
	RunLeaseUntil  time.Time `bun:"run_lease_until,nullzero"`
}

type invitationRow struct {
	bun.BaseModel `bun:"table:yow_bridge_invitations"`

	TokenHash   string    `bun:"token_hash,pk"`
	UserID      int64     `bun:"user_id"`
	HouseholdID int64     `bun:"household_id"`
	Kind        string    `bun:"kind"`
	SessionHash string    `bun:"session_hash"`
	Challenge   string    `bun:"challenge"`
	ExpiresAt   time.Time `bun:"expires_at"`
	UsedAt      time.Time `bun:"used_at,nullzero"`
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

func (r *scaleRow) scale() Scale {
	return Scale{DeviceID: r.DeviceID, MAC: r.MAC, Model: r.Model, Secret: r.Secret,
		HardwareVersion: r.HardwareVersion, BootloaderVersion: r.BootloaderVersion, FirmwareVersion: r.FirmwareVersion,
		OwnerHost: r.OwnerHost, OwnerTransport: r.OwnerTransport, Captured: r.Captured,
		CapturedAt: utc(r.CapturedAt), CaptureState: r.CaptureState, CaptureError: r.CaptureError}
}

func (s *SQL) openScale(r *scaleRow) (Scale, error) {
	var err error
	if r.Secret, err = s.open(secretContext(r.DeviceID), r.Secret); err != nil {
		return Scale{}, err
	}
	if r.Captured, err = s.open(capturedContext(r.DeviceID), r.Captured); err != nil {
		return Scale{}, err
	}
	return r.scale(), nil
}

func (s *SQL) UpsertScale(ctx context.Context, sc Scale) error {
	if !ValidMAC(sc.MAC) {
		return ErrBadMAC
	}
	row := &scaleRow{DeviceID: sc.DeviceID, MAC: sc.MAC, Model: sc.Model, Secret: s.seal(secretContext(sc.DeviceID), sc.Secret),
		HardwareVersion: sc.HardwareVersion, BootloaderVersion: sc.BootloaderVersion, FirmwareVersion: sc.FirmwareVersion,
		OwnerHost: sc.OwnerHost, OwnerTransport: sc.OwnerTransport}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// The rows that share the MAC or the device id: none (insert), the scale itself (update) or
		// another scale (refuse).
		var same []scaleRow
		if err := tx.NewSelect().Model(&same).Column("device_id", "mac").
			Where("mac = ? OR device_id = ?", sc.MAC, sc.DeviceID).Scan(ctx); err != nil {
			return err
		}
		switch {
		case len(same) == 0:
			_, err := tx.NewInsert().Model(row).Exec(ctx)
			return err
		case len(same) == 1 && same[0].MAC == sc.MAC && same[0].DeviceID == sc.DeviceID:
			_, err := tx.NewUpdate().Model(row).Column("model", "secret", "hardware_version", "bootloader_version",
				"firmware_version", "owner_host", "owner_transport").WherePK().Exec(ctx)
			return err
		}
		return ErrDeviceMismatch
	})
}

func (s *SQL) scaleWhere(ctx context.Context, col string, v any) (Scale, error) {
	var r scaleRow
	if err := s.db.NewSelect().Model(&r).Where(col+" = ?", v).Scan(ctx); err != nil {
		return Scale{}, notFound(err)
	}
	return s.openScale(&r)
}

func (s *SQL) ScaleByMAC(ctx context.Context, mac string) (Scale, error) {
	return s.scaleWhere(ctx, "mac", mac)
}

func (s *SQL) ScaleByDevice(ctx context.Context, deviceID int64) (Scale, error) {
	return s.scaleWhere(ctx, "device_id", deviceID)
}

func (s *SQL) ListScales(ctx context.Context) ([]Scale, error) {
	var rows []scaleRow
	if err := s.db.NewSelect().Model(&rows).ExcludeColumn("secret", "captured").OrderExpr("device_id").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]Scale, len(rows))
	for i := range rows {
		out[i] = rows[i].scale()
	}
	return out, nil
}

func (s *SQL) DeleteScale(ctx context.Context, deviceID int64) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for _, q := range []string{"DELETE FROM yow_slots WHERE device_id = ?", "DELETE FROM yow_sessions WHERE device_id = ?"} {
			if _, err := tx.ExecContext(ctx, q, deviceID); err != nil {
				return err
			}
		}
		return one(tx.ExecContext(ctx, "DELETE FROM yow_scales WHERE device_id = ?", deviceID))
	})
}

func (s *SQL) SetCaptured(ctx context.Context, deviceID int64, captured string, at time.Time) error {
	return one(s.db.NewUpdate().Model((*scaleRow)(nil)).Set("captured = ?", s.seal(capturedContext(deviceID), captured)).
		Set("captured_at = ?", utc(at)).Set("capture_state = ?", "captured").Set("capture_error = ?", "").
		Where("device_id = ?", deviceID).Exec(ctx))
}

func (s *SQL) SetCaptureState(ctx context.Context, deviceID int64, state, errText string) error {
	return one(s.db.NewUpdate().Model((*scaleRow)(nil)).Set("capture_state = ?", state).Set("capture_error = ?", errText).
		Where("device_id = ?", deviceID).Exec(ctx))
}

func (s *SQL) ReplaceSlots(ctx context.Context, deviceID int64, slots []Slot) error {
	rows, err := s.slotRows(deviceID, slots)
	if err != nil {
		return err
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		exists, err := tx.NewSelect().Model((*scaleRow)(nil)).Where("device_id = ?", deviceID).Exists(ctx)
		if err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		return writeSlots(ctx, tx, deviceID, rows)
	})
}

func (s *SQL) UpdateSlots(ctx context.Context, deviceID int64, change func([]Slot) ([]Slot, error)) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// The scale's row is locked first (and its slots, against a new reference weight), so that
		// the slots read here are still the slots when they are written.
		if err := one(tx.ExecContext(ctx, "UPDATE yow_scales SET device_id = device_id WHERE device_id = ?", deviceID)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE yow_slots SET device_id = device_id WHERE device_id = ?", deviceID); err != nil {
			return err
		}
		old, err := s.slots(ctx, tx, "device_id", deviceID)
		if err != nil {
			return err
		}
		slots, err := change(old)
		if err != nil {
			return err
		}
		rows, err := s.slotRows(deviceID, slots)
		if err != nil {
			return err
		}
		return writeSlots(ctx, tx, deviceID, rows)
	})
}

// slotRows checks a set of slots and seals it.
func (s *SQL) slotRows(deviceID int64, slots []Slot) ([]slotRow, error) {
	if len(slots) > MaxSlots {
		return nil, ErrTooManySlots
	}
	seen := map[int]bool{}
	rows := make([]slotRow, len(slots))
	for i, sl := range slots {
		if seen[sl.YOWUserID] {
			return nil, ErrTooManySlots
		}
		seen[sl.YOWUserID] = true
		rows[i] = slotRow{DeviceID: deviceID, YOWUserID: sl.YOWUserID, UserID: sl.UserID, ShortName: sl.ShortName,
			Screens: sl.Screens, BodyType: sl.BodyType, FMSent: sl.FMSent, Reference: s.seal(referenceContext(deviceID, sl.YOWUserID), sl.Reference)}
	}
	return rows, nil
}

func writeSlots(ctx context.Context, tx bun.Tx, deviceID int64, rows []slotRow) error {
	// What the scale was sent for a person who stays in their slot is not the writer's to forget.
	var old []slotRow
	if err := tx.NewSelect().Model(&old).Column("yow_user_id", "user_id", "fm_sent").Where("device_id = ?", deviceID).Scan(ctx); err != nil {
		return err
	}
	for i := range rows {
		for _, o := range old {
			if o.YOWUserID == rows[i].YOWUserID && o.UserID == rows[i].UserID {
				rows[i].FMSent = o.FMSent
			}
		}
	}
	if _, err := tx.NewDelete().Model((*slotRow)(nil)).Where("device_id = ?", deviceID).Exec(ctx); err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	_, err := tx.NewInsert().Model(&rows).Exec(ctx)
	return err
}

func (s *SQL) slots(ctx context.Context, db bun.IDB, col string, v any) ([]Slot, error) {
	var rows []slotRow
	if err := db.NewSelect().Model(&rows).Where(col+" = ?", v).OrderExpr("device_id, yow_user_id").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]Slot, len(rows))
	for i, r := range rows {
		ref, err := s.open(referenceContext(r.DeviceID, r.YOWUserID), r.Reference)
		if err != nil {
			return nil, err
		}
		out[i] = Slot{DeviceID: r.DeviceID, YOWUserID: r.YOWUserID, UserID: r.UserID, ShortName: r.ShortName, Screens: r.Screens, BodyType: r.BodyType, Reference: ref, FMSent: r.FMSent}
	}
	return out, nil
}

func (s *SQL) ListSlots(ctx context.Context, deviceID int64) ([]Slot, error) {
	return s.slots(ctx, s.db, "device_id", deviceID)
}

func (s *SQL) SlotsOfUser(ctx context.Context, userID int64) ([]Slot, error) {
	return s.slots(ctx, s.db, "user_id", userID)
}

func (s *SQL) UpdateReference(ctx context.Context, deviceID int64, yowUserID int, reference string) error {
	return one(s.db.NewUpdate().Model((*slotRow)(nil)).Set("reference = ?", s.seal(referenceContext(deviceID, yowUserID), reference)).
		Where("device_id = ?", deviceID).Where("yow_user_id = ?", yowUserID).Exec(ctx))
}

func (s *SQL) UpdateFMSent(ctx context.Context, deviceID int64, yowUserID int, history string) error {
	return one(s.db.NewUpdate().Model((*slotRow)(nil)).Set("fm_sent = ?", history).
		Where("device_id = ?", deviceID).Where("yow_user_id = ?", yowUserID).Exec(ctx))
}

func (s *SQL) CreateInvitation(ctx context.Context, inv Invitation) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().Model((*invitationRow)(nil)).Where("user_id = ?", inv.UserID).
			Where("household_id = ?", inv.HouseholdID).Exec(ctx); err != nil {
			return err
		}
		_, err := tx.NewInsert().Model(&invitationRow{TokenHash: inv.TokenHash, UserID: inv.UserID,
			HouseholdID: inv.HouseholdID, Kind: kindOr(inv.Kind), SessionHash: inv.SessionHash, Challenge: inv.Challenge,
			ExpiresAt: utc(inv.ExpiresAt)}).Exec(ctx)
		return err
	})
}

// kindOr is the stored kind of a record without one.
func kindOr(kind string) string {
	if kind == "" {
		return bridgerecord.KindYOW
	}
	return kind
}

func (s *SQL) ConsumeInvitation(ctx context.Context, tokenHash, kind, challenge string, now time.Time) (Invitation, error) {
	var r invitationRow
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// The update claims it: of several at once one changes the row.
		if err := one(tx.NewUpdate().Model((*invitationRow)(nil)).Set("used_at = ?", utc(now)).
			Where("token_hash = ?", tokenHash).Where("kind = ?", kind).Where("used_at IS NULL").Where("expires_at > ?", utc(now)).Exec(ctx)); err != nil {
			return err
		}
		if err := tx.NewSelect().Model(&r).Where("token_hash = ?", tokenHash).Scan(ctx); err != nil {
			return err
		}
		// Rolled back: a wrong verifier does not use the invitation up.
		if r.Challenge != "" && subtle.ConstantTimeCompare([]byte(r.Challenge), []byte(challenge)) != 1 {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return Invitation{}, err
	}
	return Invitation{TokenHash: r.TokenHash, Challenge: r.Challenge, UserID: r.UserID, HouseholdID: r.HouseholdID, Kind: r.Kind, SessionHash: r.SessionHash, ExpiresAt: utc(r.ExpiresAt)}, nil
}

func (s *SQL) PurgeInvitations(ctx context.Context, now time.Time) (int64, error) {
	res, err := s.db.NewDelete().Model((*invitationRow)(nil)).Where("expires_at <= ?", utc(now)).Exec(ctx)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (s *SQL) DeleteUserInvitations(ctx context.Context, userID int64) error {
	_, err := s.db.NewDelete().Model((*invitationRow)(nil)).Where("user_id = ?", userID).Exec(ctx)
	return err
}

func (r *bridgeRow) bridge() Bridge {
	return Bridge{HelperID: r.HelperID, CredentialHash: r.CredentialHash, UserID: r.UserID, HouseholdID: r.HouseholdID, Kind: r.Kind, SessionHash: r.SessionHash,
		CreatedAt: utc(r.CreatedAt), ExpiresAt: utc(r.ExpiresAt), Revoked: r.Revoked,
		RunID: r.RunID, RunLeaseUntil: utc(r.RunLeaseUntil)}
}

func insertBridge(ctx context.Context, db bun.IDB, b Bridge) error {
	_, err := db.NewInsert().Model(&bridgeRow{HelperID: b.HelperID, CredentialHash: b.CredentialHash, UserID: b.UserID,
		HouseholdID: b.HouseholdID, Kind: kindOr(b.Kind), SessionHash: b.SessionHash, CreatedAt: utc(b.CreatedAt), ExpiresAt: utc(b.ExpiresAt),
		Revoked: b.Revoked, RunID: b.RunID, RunLeaseUntil: utc(b.RunLeaseUntil)}).Exec(ctx)
	return err
}

func (s *SQL) CreateBridge(ctx context.Context, b Bridge) error { return insertBridge(ctx, s.db, b) }

func (s *SQL) PairBridge(ctx context.Context, b Bridge, now time.Time) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// The update comes first: it locks the user's pairing, so that it cannot connect in between.
		if _, err := tx.NewUpdate().Model((*bridgeRow)(nil)).Set("revoked = revoked").
			Where("user_id = ?", b.UserID).Where("household_id = ?", b.HouseholdID).Where("revoked = ?", false).Exec(ctx); err != nil {
			return err
		}
		live, err := tx.NewSelect().Model((*bridgeRow)(nil)).Where("user_id = ?", b.UserID).Where("household_id = ?", b.HouseholdID).
			Where("revoked = ?", false).Where("run_id <> ''").Where("run_lease_until > ?", utc(now)).Where("expires_at > ?", utc(now)).Exists(ctx)
		if err != nil {
			return err
		}
		if live {
			return ErrLive
		}
		if _, err := tx.NewUpdate().Model((*bridgeRow)(nil)).Set("revoked = ?", true).Set("run_id = ?", "").
			Set("run_lease_until = NULL").Where("user_id = ?", b.UserID).Where("household_id = ?", b.HouseholdID).
			Where("revoked = ?", false).Exec(ctx); err != nil {
			return err
		}
		return insertBridge(ctx, tx, b)
	})
}

func (s *SQL) BridgeOfUser(ctx context.Context, userID, householdID int64, now time.Time) (Bridge, error) {
	var r bridgeRow
	if err := s.db.NewSelect().Model(&r).Where("user_id = ?", userID).Where("household_id = ?", householdID).
		Where("revoked = ?", false).Where("expires_at > ?", utc(now)).Scan(ctx); err != nil {
		return Bridge{}, notFound(err)
	}
	return r.bridge(), nil
}

func (s *SQL) BridgeByCredential(ctx context.Context, credentialHash string, now time.Time) (Bridge, error) {
	var r bridgeRow
	if err := s.db.NewSelect().Model(&r).Where("credential_hash = ?", credentialHash).
		Where("revoked = ?", false).Where("expires_at > ?", utc(now)).Scan(ctx); err != nil {
		return Bridge{}, notFound(err)
	}
	return r.bridge(), nil
}

func (s *SQL) ListBridges(ctx context.Context) ([]Bridge, error) {
	var rows []bridgeRow
	if err := s.db.NewSelect().Model(&rows).OrderExpr("helper_id").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]Bridge, len(rows))
	for i := range rows {
		out[i] = rows[i].bridge()
	}
	return out, nil
}

func (s *SQL) RevokeBridge(ctx context.Context, helperID string) error {
	return one(s.db.NewUpdate().Model((*bridgeRow)(nil)).Set("revoked = ?", true).Set("run_id = ?", "").
		Set("run_lease_until = NULL").Where("helper_id = ?", helperID).Exec(ctx))
}

func (s *SQL) AcquireRun(ctx context.Context, helperID, runID string, now, until time.Time) error {
	exists, err := s.db.NewSelect().Model((*bridgeRow)(nil)).Where("helper_id = ?", helperID).Where("revoked = ?", false).Exists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	res, err := s.db.NewUpdate().Model((*bridgeRow)(nil)).Set("run_id = ?", runID).Set("run_lease_until = ?", utc(until)).
		Where("helper_id = ?", helperID).Where("revoked = ?", false).
		Where("(run_id = '' OR run_id = ? OR run_lease_until IS NULL OR run_lease_until <= ?)", runID, utc(now)).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrLeaseHeld
	}
	return nil
}

func (s *SQL) ReleaseRun(ctx context.Context, helperID, runID string, until time.Time) (bool, error) {
	res, err := s.db.NewUpdate().Model((*bridgeRow)(nil)).Set("run_id = ?", "").Set("run_lease_until = NULL").
		Where("helper_id = ?", helperID).Where("run_id = ?", runID).Where("run_lease_until <= ?", utc(until)).Exec(ctx)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}
