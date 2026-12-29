package app

import (
	"context"

	"github.com/uptrace/bun"

	mainbackend "github.com/trueforge-org/dexafix/pkg/backend/main"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalegateway "github.com/trueforge-org/dexafix/pkg/withings/gateway"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matgateway "github.com/trueforge-org/dexafix/pkg/withings/wsm02/gateway"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

// StartYow runs the YOW gateway in this process (design section 16.3, mount file). The gateway calls
// the backend's gateway door through the in-process transport, with a random yow secret that the
// backend accepts and nobody else knows, so the same guards apply as with two processes. The
// listeners are real sockets. Stop it with Close of the returned service, before Close of the server.
func (s *Server) StartYow(ctx context.Context, listen, tlsListen, version string) (*scalegateway.Service, error) {
	secret := randomHex(32)
	s.Backend.SetYowSecrets(secret)
	h := s.Backend.InternalHandler()
	return scalegateway.Start(ctx, scaleapi.InProcess(h, secret),
		scalegateway.StartOptions{Listen: listen, TLSListen: tlsListen, Version: version,
			Sites: []scalegateway.Site{matgateway.Mount(matapi.InProcess(h, secret))}})
}

// yowBackendOptions gives the backend the YOW tables when the store keeps them (a store opened with
// the YOW migration domain, see cmd/yow_mount.go); other stores get none.
func yowBackendOptions(st store.Store) []mainbackend.Option {
	db, ok := st.(interface {
		DB() *bun.DB
		Sealer() sqlstore.Sealer
	})
	if !ok {
		return nil
	}
	mats := matstore.NewSQL(db.DB(), db.Sealer())
	reg := yowstore.NewSQL(db.DB(), db.Sealer())
	return []mainbackend.Option{mainbackend.WithYOW(reg, reg), mainbackend.WithWSM02(mats, mats)}
}
