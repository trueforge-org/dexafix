package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
	matbackend "github.com/trueforge-org/dexafix/pkg/withings/wsm02/backend"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// The Sleep mat side of a bridge enrolment (WSM02, design sections 24.5 and the Sleep mat plan).
// The household comes from the bridge pairing, never from the record or a browser. Both secrets
// are sealed in the main store before the mat may complete its set-up: the factory secret from the
// identity probe and a newly made account secret installed with the server-only sleep.set_account.
// The mat stays pending until its first verified login activates it. Secrets are only ever handed
// back to the server's bridge command path, never relayed to a browser or written to the audit log.

const (
	auditWSM02Enroll  = "wsm02.enroll"
	auditWSM02Attempt = "wsm02.enroll_attempt"
	auditWSM02NewMat  = "wsm02.enroll_new"
)

func init() {
	auditLabels[auditWSM02Enroll] = "Sleep mat enrolled"
	auditLabels[auditWSM02Attempt] = "Sleep mat enrolment tried"
	auditLabels[auditWSM02NewMat] = "New Sleep mat for a household"
}

const (
	yowSleepNotOwnerMsg   bridgebackend.Refusal = "Only an owner of the household can add a Sleep mat."
	yowSleepRegisteredMsg bridgebackend.Refusal = "This Sleep mat is already registered on this server. Ask its owner or an administrator to remove it first."
	yowSleepNoRoomMsg     bridgebackend.Refusal = "The household has no room for another Sleep mat."
	yowSleepTooManyTries  bridgebackend.Refusal = "You tried to add too many devices today. Try again tomorrow."
	yowSleepTooManyNew    bridgebackend.Refusal = "You added too many new devices today. Try again tomorrow."
	yowSleepNoDeviceMsg   bridgebackend.Refusal = "No Sleep mat of this household is enrolled yet. Enrol it first."
	yowSleepIncompleteMsg bridgebackend.Refusal = "The Sleep mat's secrets are not stored yet. Enrol it again before completing the set-up."
)

// yowSleepAccount is the mat's local account number and 32-character account secret for the
// server-only sleep.set_account command. Secret never goes to a browser, a log or the audit log.
type yowSleepAccount struct {
	UserID uint32
	Secret string
}

// yowSleepEnrolment is what sleep.enroll leaves in the store: the pending mat and the account
// credentials the server sends to the bridge next. Known is true when a mat of the same household
// was resumed and its secrets rotated.
type yowSleepEnrolment struct {
	DeviceID int64
	MAC      string
	Known    bool
	Account  yowSleepAccount
}

// yowSleepRotator is the optional in-place secret rotation the SQL registry provides. A registry
// without it can still resume a mat whose factory secret did not change.
type yowSleepRotator interface {
	RotateSecrets(ctx context.Context, deviceID int64, secret, accountSecret string, firmware, bootloader int, gattLayout string, at time.Time) error
}

// yowSleepEnrol handles the validated DEXAFIX-WSM02-device-v1 record of a sleep.enroll reply. The
// actor must be an active owner of the household of the pairing. A MAC bound to another household
// is refused without touching its secret; the same household resumes the mat and rotates its
// factory and account secrets, keeping its device id. A new mat is created pending with both
// secrets sealed; its first verified login (Service.login -> UpdateAfterLogin) activates it.
func (s *Backend) yowSleepEnrol(ctx context.Context, a bridgebackend.Actor, rec bridgeproto.SleepRecord, label, zone string) (yowSleepEnrolment, error) {
	raw, _ := json.Marshal(rec) // our own record type: cannot fail
	checked, err := bridgeproto.ParseSleepRecord(raw, time.Now())
	if err != nil {
		return yowSleepEnrolment{}, err
	}
	rec = checked
	u, err := s.yowSleepActor(ctx, a)
	if err != nil {
		return yowSleepEnrolment{}, err
	}
	if err := s.yowSleepLimit(ctx, a, u.IsAdmin()); err != nil {
		return yowSleepEnrolment{}, err
	}
	label = strings.TrimSpace(label)
	if !validScaleLabel(label) {
		label = ""
	}
	zone = strings.TrimSpace(zone)
	if !validZone(zone) {
		zone = ""
	}
	now := time.Now()
	var reserved int64
	var duplicate error
	for attempt := 0; attempt < 2; attempt++ {
		old, err := s.yow.mats.DeviceByMAC(ctx, rec.MAC)
		switch {
		case err == nil:
			return s.yowSleepResume(ctx, a, old, rec, label, zone, reserved)
		case !errors.Is(err, matstore.ErrNotFound):
			if reserved != 0 {
				s.unreserve(ctx, reserved)
			}
			return yowSleepEnrolment{}, err
		}
		if reserved == 0 && !u.IsAdmin() {
			id, ok, err := s.reserve(ctx, yowEnroller{UserID: a.UserID, HouseholdID: a.Household, IP: a.IP}, auditWSM02NewMat, "", store.AuditCap{Since: now.Add(-deviceDay), Max: maxNewScalesPerDay})
			if err != nil {
				return yowSleepEnrolment{}, err
			}
			if !ok {
				return yowSleepEnrolment{}, yowSleepTooManyNew
			}
			reserved = id
		}
		newLabel := label
		if newLabel == "" {
			if p, ok := yowprofile.SleepLookup(rec.Model); ok {
				newLabel = p.Label
			}
		}
		dev, err := s.store.CreateSharedDevice(ctx, models.SharedDevice{Kind: matbackend.DeviceKind, Label: newLabel, TimeZone: zone, Enabled: true, HouseholdID: a.Household})
		if err != nil {
			if reserved != 0 {
				s.unreserve(ctx, reserved)
			}
			if errors.Is(err, store.ErrHouseholdDevicesFull) {
				return yowSleepEnrolment{}, yowSleepNoRoomMsg
			}
			return yowSleepEnrolment{}, err
		}
		accountSecret := randomHex(16) // 32 ASCII characters
		err = s.yow.mats.AddDevice(ctx, matstore.Device{DeviceID: dev.ID, MAC: rec.MAC, Secret: rec.SessionSecret, AccountSecret: accountSecret,
			Firmware: int(rec.FirmwareVersion), Bootloader: int(rec.BootloaderVersion), GATTLayout: rec.GATTLayout, State: matstore.StatePending}, now)
		if err != nil {
			_ = s.store.DeleteSharedDevice(context.WithoutCancel(ctx), dev.ID) // do not leave a device without its mat row
			if errors.Is(err, matstore.ErrDuplicate) {
				if attempt == 0 {
					continue // another enrolment made the row: re-read it and never overwrite its secret
				}
				duplicate = err
				break
			}
			if reserved != 0 {
				s.unreserve(ctx, reserved)
			}
			return yowSleepEnrolment{}, err
		}
		// The record of a new mat stays as the daily count.
		s.yowActorAudit(ctx, a, auditWSM02Enroll, yowEnrolDetail(dev.ID, rec.Model))
		s.yowTellCoOwners(ctx, a.Household, a.UserID, auditWSM02Enroll, func(who, h string) string {
			return who + " added " + sleepDeviceName(dev) + " to " + h + "."
		})
		return yowSleepEnrolment{DeviceID: dev.ID, MAC: rec.MAC, Account: yowSleepAccount{UserID: yowSleepAccountUser(nil), Secret: accountSecret}}, nil
	}
	if reserved != 0 {
		s.unreserve(ctx, reserved)
	}
	return yowSleepEnrolment{}, duplicate
}

// yowSleepResume updates the mat of the same household in place, keeping its device id, state,
// settings and sleepers. A new account secret always replaces the old one; the factory secret is
// rotated when the registry can do it. The old sessions end.
func (s *Backend) yowSleepResume(ctx context.Context, a bridgebackend.Actor, old matstore.Device, rec bridgeproto.SleepRecord, label, zone string, reserved int64) (yowSleepEnrolment, error) {
	if reserved != 0 {
		s.unreserve(ctx, reserved)
	}
	dev, err := s.store.GetSharedDevice(ctx, old.DeviceID)
	if err != nil {
		return yowSleepEnrolment{}, err
	}
	if dev.HouseholdID != a.Household {
		return yowSleepEnrolment{}, yowSleepRegisteredMsg
	}
	if label == "" {
		label = dev.Label
	}
	if zone == "" {
		zone = dev.TimeZone
	}
	if err := s.store.UpdateSharedDevice(ctx, dev.ID, label, zone, dev.Enabled); err != nil {
		return yowSleepEnrolment{}, err
	}
	accountSecret := randomHex(16)
	now := time.Now()
	if rot, ok := s.yow.mats.Registry.(yowSleepRotator); ok {
		if err := rot.RotateSecrets(ctx, old.DeviceID, rec.SessionSecret, accountSecret, int(rec.FirmwareVersion), int(rec.BootloaderVersion), rec.GATTLayout, now); err != nil {
			return yowSleepEnrolment{}, err
		}
	} else {
		if old.Secret != rec.SessionSecret {
			return yowSleepEnrolment{}, errors.New("Sleep mat key rotation is not available")
		}
		if err := s.yow.mats.SetAccountSecret(ctx, old.DeviceID, accountSecret, now); err != nil {
			return yowSleepEnrolment{}, err
		}
	}
	if err := s.yow.mats.DeleteDeviceSessions(ctx, old.DeviceID); err != nil {
		return yowSleepEnrolment{}, err
	}
	sleepers, err := s.yow.mats.Sleepers(ctx, old.DeviceID)
	if err != nil {
		return yowSleepEnrolment{}, err
	}
	s.yowActorAudit(ctx, a, auditWSM02Enroll, yowEnrolDetail(old.DeviceID, rec.Model))
	s.yowTellCoOwners(ctx, a.Household, a.UserID, auditWSM02Enroll, func(who, h string) string {
		return who + " set up " + sleepDeviceName(dev) + " of " + h + " again."
	})
	return yowSleepEnrolment{DeviceID: old.DeviceID, MAC: rec.MAC, Known: true, Account: yowSleepAccount{UserID: yowSleepAccountUser(sleepers), Secret: accountSecret}}, nil
}

// yowSleepAccount returns the credentials for the server-only sleep.set_account of the mat of the
// actor's household. An account secret that is not sealed yet is made and sealed now.
func (s *Backend) yowSleepAccount(ctx context.Context, a bridgebackend.Actor, mac string) (yowSleepAccount, error) {
	mat, _, _, err := s.yowSleepBinding(ctx, a, mac)
	if err != nil {
		return yowSleepAccount{}, err
	}
	return s.yowSleepAccountFor(ctx, mat)
}

// yowSleepComplete checks that both secrets are sealed before the server lets the bridge complete
// the set-up. An account secret that is missing is made and sealed now.
func (s *Backend) yowSleepComplete(ctx context.Context, a bridgebackend.Actor, mac string) error {
	mat, _, _, err := s.yowSleepBinding(ctx, a, mac)
	if err != nil {
		return err
	}
	_, err = s.yowSleepAccountFor(ctx, mat)
	return err
}

func (s *Backend) yowSleepAccountFor(ctx context.Context, mat matstore.Device) (yowSleepAccount, error) {
	if mat.Secret == "" {
		return yowSleepAccount{}, yowSleepIncompleteMsg
	}
	secret, err := s.yow.mats.BluetoothAccountKey(ctx, mat)
	if err != nil {
		return yowSleepAccount{}, err
	}
	if secret == "" {
		secret = randomHex(16)
		if err := s.yow.mats.SetAccountSecret(ctx, mat.DeviceID, secret, time.Now()); err != nil {
			return yowSleepAccount{}, err
		}
	}
	sleepers, err := s.yow.mats.Sleepers(ctx, mat.DeviceID)
	if err != nil {
		return yowSleepAccount{}, err
	}
	return yowSleepAccount{UserID: yowSleepAccountUser(sleepers), Secret: secret}, nil
}

func (s *Backend) yowSleepBinding(ctx context.Context, a bridgebackend.Actor, mac string) (matstore.Device, models.SharedDevice, models.User, error) {
	u, err := s.yowSleepActor(ctx, a)
	if err != nil {
		return matstore.Device{}, models.SharedDevice{}, models.User{}, err
	}
	mat, err := s.yow.mats.DeviceByMAC(ctx, mac)
	if errors.Is(err, matstore.ErrNotFound) {
		return matstore.Device{}, models.SharedDevice{}, models.User{}, yowSleepNoDeviceMsg
	}
	if err != nil {
		return matstore.Device{}, models.SharedDevice{}, models.User{}, err
	}
	dev, err := s.store.GetSharedDevice(ctx, mat.DeviceID)
	if err != nil {
		return matstore.Device{}, models.SharedDevice{}, models.User{}, err
	}
	if dev.HouseholdID != a.Household {
		return matstore.Device{}, models.SharedDevice{}, models.User{}, yowSleepRegisteredMsg
	}
	return mat, dev, u, nil
}

func (s *Backend) yowSleepActor(ctx context.Context, a bridgebackend.Actor) (models.User, error) {
	if s.yow == nil || s.yow.mats == nil || s.yow.mats.Registry == nil || s.yow.mats.State == nil {
		return models.User{}, errors.New("Sleep mat support is not enabled")
	}
	u, err := s.store.GetUser(ctx, a.UserID)
	if err != nil {
		return models.User{}, err
	}
	if !s.yowSleepOwner(ctx, a.UserID, a.Household) {
		return models.User{}, yowSleepNotOwnerMsg
	}
	return u, nil
}

func (s *Backend) yowSleepLimit(ctx context.Context, a bridgebackend.Actor, admin bool) error {
	if admin {
		return nil
	}
	_, ok, err := s.reserve(ctx, yowEnroller{UserID: a.UserID, HouseholdID: a.Household, IP: a.IP}, auditWSM02Attempt, "", store.AuditCap{Since: time.Now().Add(-deviceDay), Max: maxEnrolAttemptsPerDay})
	if err != nil {
		return err
	}
	if !ok {
		return yowSleepTooManyTries
	}
	return nil
}

// yowSleepAccountUser is the mat's account number: the open sleeper's wire id, or the next one.
func yowSleepAccountUser(sleepers []matstore.Sleeper) uint32 {
	var last, open int
	for _, sl := range sleepers {
		if sl.WireID > last {
			last = sl.WireID
		}
		if sl.ValidUntil.IsZero() && sl.WireID > 0 {
			open = sl.WireID
		}
	}
	if open > 0 {
		return uint32(open)
	}
	return uint32(last + 1)
}

func sleepDeviceName(d models.SharedDevice) string {
	if d.Label == "" {
		return "a Sleep mat"
	}
	return "the Sleep mat " + strconv.Quote(d.Label)
}
