package matstore

import (
	"context"
	"time"
)

// RotateSecrets replaces a mat's sealed factory and account secrets and its recorded firmware
// details in place, keeping its device id, state, settings, sleepers and creation time. It is used
// when the same household sets a mat up again with new secrets (key rotation and resume).
func (s *SQL) RotateSecrets(ctx context.Context, deviceID int64, secret, accountSecret string, firmware, bootloader int, gattLayout string, at time.Time) error {
	res, err := s.db.NewUpdate().Model((*deviceRow)(nil)).
		Set("secret = ?", s.seal(secretContext(deviceID), secret)).
		Set("account_secret = ?", s.seal(accountSecretContext(deviceID), accountSecret)).
		Set("firmware = ?", firmware).
		Set("bootloader = ?", bootloader).
		Set("gatt_layout = ?", gattLayout).
		Set("updated_at = ?", utc(at)).
		Where("device_id = ?", deviceID).Exec(ctx)
	return one(res, err)
}
