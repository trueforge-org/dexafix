package matstore

import (
	"context"
	"github.com/uptrace/bun"
	"time"
)

// RotateSecrets replaces a mat's sealed factory and account secrets and its recorded firmware
// details in place, keeping its device id, state, settings, sleepers and creation time. It is used
// when the same household sets a mat up again with new secrets (key rotation and resume).
func (s *SQL) RotateSecrets(ctx context.Context, deviceID int64, secret, accountSecret string, firmware, bootloader int, gattLayout string, at time.Time) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewUpdate().Model((*deviceRow)(nil)).
			Set("secret = ?", s.seal(secretContext(deviceID), secret)).
			Set("account_secret = ?", s.seal(accountSecretContext(deviceID), accountSecret)).
			Set("firmware = ?", firmware).
			Set("bootloader = ?", bootloader).
			Set("gatt_layout = ?", gattLayout).
			Set("updated_at = ?", utc(at)).
			Where("device_id = ?", deviceID).Exec(ctx)
		if err := one(res, err); err != nil {
			return err
		}
		// A reset has installed its own account key and invalidated any outstanding offers.
		for _, table := range []string{"wsm02_key_state", "wsm02_wifi_state", "wsm02_commands", "wsm02_sleep_state"} {
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE device_id = ?", deviceID); err != nil {
				return err
			}
		}
		return nil
	})
}
