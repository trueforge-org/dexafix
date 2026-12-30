package mainbackend

import (
	"context"
	"strings"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/overlay/content"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// DeviceCA is one public CA certificate made by `dexafix secrets init` for a device model's folder.
// PEM contains the certificate only, never a private key. Folder is the device certificate folder
// name (for example "wbs13" or "wup01") that supplies it.
type DeviceCA struct {
	Folder string
	PEM    string
}

// WithDeviceCAs registers the public CA certificates that `dexafix secrets init` made for the
// devices. At start the backend stores valid certificates in the overlay content library with
// source "init", so an administrator can switch the matching plans on without uploading anything.
// Content supplied this way cannot be deleted from the page while it is supplied; content that is
// no longer supplied becomes ordinary upload content. A malformed entry or one holding a private key
// is logged and skipped; it does not stop the backend.
func WithDeviceCAs(cas []DeviceCA) Option {
	return func(s *Backend) {
		s.deviceCAs = append([]DeviceCA{}, cas...)
		s.deviceCAsSet = true
	}
}

func (s *Backend) registerDeviceCAs(ctx context.Context) error {
	if !s.deviceCAsSet {
		return nil
	}
	supplied := map[string]bool{}
	for _, ca := range s.deviceCAs {
		folder := strings.ToLower(strings.TrimSpace(ca.Folder))
		if folder == "" {
			log.Warn().Msg("overlay: a device CA has no device folder; skipped")
			continue
		}
		der, err := content.Certificate([]byte(ca.PEM))
		if err != nil {
			log.Warn().Err(err).Str("folder", folder).Msg("overlay: a device CA is not a valid certificate; skipped")
			continue
		}
		c := store.OverlayContent{SHA256: content.SHA256(der), MediaType: content.MediaTypeX509CA, Data: der,
			Source: store.OverlaySourceInit, DeviceFolder: folder}
		if err := s.store.RegisterOverlayContent(ctx, c); err != nil {
			return err
		}
		supplied[c.SHA256] = true
	}
	existing, err := s.store.ListOverlayContents(ctx)
	if err != nil {
		return err
	}
	for _, c := range existing {
		if c.Source != store.OverlaySourceInit || supplied[c.SHA256] {
			continue
		}
		c.Source, c.DeviceFolder = store.OverlaySourceUpload, ""
		if err := s.store.RegisterOverlayContent(ctx, c); err != nil {
			return err
		}
	}
	return nil
}
