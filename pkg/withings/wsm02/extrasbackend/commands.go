package extrasbackend

import (
	"context"
	"time"

	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

// QueuedCommand is one X-Yow-Cmd waiting for the mat's next TLS reply.
type QueuedCommand struct {
	Kind      matlive.Command
	QueuedAt  time.Time
	ExpiresAt time.Time
}

// CommandRepository stores at most one queued command per kind for a device. Put upserts the
// command of its kind.
type CommandRepository interface {
	Commands(ctx context.Context, deviceID int64) ([]QueuedCommand, error)
	PutCommand(ctx context.Context, deviceID int64, command QueuedCommand) error
	DeleteCommand(ctx context.Context, deviceID int64, kind matlive.Command) error
}

func validCommand(kind matlive.Command) bool {
	switch kind {
	case matlive.CommandReboot, matlive.CommandBLE, matlive.CommandLive,
		matlive.CommandClipsOn, matlive.CommandClipsOff:
		return true
	}
	return false
}

// CommandSupported reports whether a patched build of this number reads the command.
func CommandSupported(build int, kind matlive.Command) bool {
	switch kind {
	case matlive.CommandReboot, matlive.CommandBLE:
		return matextras.AtLeast(build, matextras.BuildReboot)
	case matlive.CommandLive:
		return matextras.AtLeast(build, matextras.BuildLive)
	case matlive.CommandClipsOn, matlive.CommandClipsOff:
		return matextras.AtLeast(build, matextras.BuildClips)
	}
	return false
}

func commandPriority(kind matlive.Command) int {
	if kind == matlive.CommandClipsOn || kind == matlive.CommandClipsOff {
		return 1
	}
	return 0
}

func earlierCommand(a, b QueuedCommand) bool {
	if pa, pb := commandPriority(a.Kind), commandPriority(b.Kind); pa != pb {
		return pa < pb
	}
	if !a.QueuedAt.Equal(b.QueuedAt) {
		return a.QueuedAt.Before(b.QueuedAt)
	}
	return a.Kind < b.Kind
}

// QueueCommand queues one check-in command with the configured CommandTTL, replacing an older
// command of the same kind. The caller still has to deliver it on a TLS reply to an allowed route.
func (s *Service) QueueCommand(ctx context.Context, deviceID int64, kind matlive.Command) (QueuedCommand, error) {
	if !validCommand(kind) {
		return QueuedCommand{}, ErrBadCommand
	}
	now := s.now()
	c := QueuedCommand{Kind: kind, QueuedAt: now, ExpiresAt: now.Add(s.o.CommandTTL)}
	if err := s.o.Repo.PutCommand(ctx, deviceID, c); err != nil {
		return QueuedCommand{}, err
	}
	return c, nil
}

// NextCommand returns and removes the next command for a TLS reply. Without TLS nothing is
// consumed, because the mat ignores X-Yow-Cmd on plain HTTP. Expired and unknown commands are
// removed; a command the mat's build does not support stays queued until it expires. A queued
// reboot, ble or live goes before a clips command, and the oldest of a group goes first.
func (s *Service) NextCommand(ctx context.Context, deviceID int64, build int, tls bool) (matlive.Command, bool, error) {
	commands, err := s.o.Repo.Commands(ctx, deviceID)
	if err != nil {
		return "", false, err
	}
	now := s.now()
	var best QueuedCommand
	found := false
	for _, c := range commands {
		if !validCommand(c.Kind) || !now.Before(c.ExpiresAt) {
			if err := s.o.Repo.DeleteCommand(ctx, deviceID, c.Kind); err != nil {
				return "", false, err
			}
			continue
		}
		if !tls || !CommandSupported(build, c.Kind) {
			continue
		}
		if !found || earlierCommand(c, best) {
			best, found = c, true
		}
	}
	if !found {
		return "", false, nil
	}
	if err := s.o.Repo.DeleteCommand(ctx, deviceID, best.Kind); err != nil {
		return "", false, err
	}
	return best.Kind, true, nil
}
