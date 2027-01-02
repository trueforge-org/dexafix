package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"

	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"

	"github.com/trueforge-org/dexafix/pkg/app"
	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalegateway "github.com/trueforge-org/dexafix/pkg/withings/gateway"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matgateway "github.com/trueforge-org/dexafix/pkg/withings/wsm02/gateway"
)

// `serve yow` is the YOW gateway: the one process that faces the scales (plain HTTP on the LAN, and
// HTTPS) and takes no part in any decision. It has no database and no keys. It passes each scale
// request to the api process over its internal address, with the yow secret (its own door,
// /internal/v1/yow, which the service and worker secrets do not open), and frames the answer. Its
// settings (on or off, the YOW host, the certificate) are pulled from the api every 30 seconds.
// This file is a mount file for pkg/yow and pkg/withings (design section 16.3).

func addYowListenFlags(c *cobra.Command) {
	c.Flags().String("yow-listen", envOr("DEXAFIX_YOW_LISTEN", ""), "address of the plain HTTP listener for YOW scales, such as :8090 (empty: off)")
	c.Flags().String("yow-tls-listen", envOr("DEXAFIX_YOW_TLS_LISTEN", ""), "address of the HTTPS listener for YOW scales, such as :8443 (empty: off); its certificate is the YOW certificate of the Admin page")
	c.Flags().String("yow-live-listen", envOr("DEXAFIX_YOW_LIVE_LISTEN", ""), "UDP address of the listener for the Withings Sleep mat live stream, such as :8446 (empty: off)")
}

var serveYowCmd = &cobra.Command{
	Use:   "yow",
	Short: "Run the YOW gateway: it faces the scales and has no database",
	Long: `Run the YOW gateway. It listens for the requests of YOW scales (--yow-listen for plain HTTP,
--yow-tls-listen for HTTPS), keeps them within hard limits (body 128 KiB, 10 s for the headers,
60 s a request, 256 connections and 8 per address (not counted for a trusted proxy), a rate per
address) and passes each to the api
process (dexafix serve api) over its internal address, authenticated with the yow secret. It has
no database and no encryption key and decides nothing.

Whether YOW is on, the YOW host and the certificate are settings of the Admin page: the gateway pulls
them every 30 seconds and applies them without a restart. Until it has them it answers 503.`,
	Example: `dexafix serve yow --backend-url https://api:8081 --yow-secret-file /run/secrets/yow_secret --yow-listen :8090 --yow-tls-listen :8443`,
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		listen, _ := cmd.Flags().GetString("yow-listen")
		tlsListen, _ := cmd.Flags().GetString("yow-tls-listen")
		liveListen, _ := cmd.Flags().GetString("yow-live-listen")
		if listen == "" && tlsListen == "" && liveListen == "" {
			return errors.New("nothing to serve: give --yow-listen (DEXAFIX_YOW_LISTEN), --yow-tls-listen (DEXAFIX_YOW_TLS_LISTEN) or --yow-live-listen (DEXAFIX_YOW_LIVE_LISTEN)")
		}
		backend, _ := cmd.Flags().GetString("backend-url")
		if backend == "" {
			return errors.New("--backend-url (DEXAFIX_BACKEND_URL) is required: the internal address of the api process, such as http://api:8081")
		}
		path, _ := cmd.Flags().GetString("yow-secret-file")
		secrets, err := loadYowSecrets(path)
		if err != nil {
			return err
		}
		for _, name := range []string{"DEXAFIX_DSN_FILE", "DEXAFIX_ENCRYPTION_KEY", "DEXAFIX_SERVICE_SECRET_FILE", "DEXAFIX_VALKEY_URL", "DEXAFIX_VALKEY_URL_FILE"} {
			if os.Getenv(name) != "" {
				log.Warn().Str("variable", name).Msg("ignored: the YOW gateway has no database and no service secret")
			}
		}
		hc, secured, err := backendHTTPClient(cmd, backend)
		if err != nil {
			return err
		}
		client, err := scaleapi.New(backend, hc, secrets[0])
		if err != nil {
			return err
		}
		if u, perr := url.Parse(backend); perr == nil && !secured && !privateHost(u.Hostname()) {
			log.Warn().Str("backend", backend).Msg("the backend is reached over plain HTTP at an address that is not private: " +
				"use a private network or mutual TLS (dexafix secrets mtls --link yow)")
		}
		mats, err := matapi.New(backend, hc, secrets[0])
		if err != nil {
			return err
		}
		diag := diagnostics.NewBuffer()
		diagStop := startDiagnosticsReporter(diag, client.ReportDiagnostics)
		defer diagStop() // after svc.Close, so the stopped event is flushed
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		var live *matgateway.Live
		if liveListen != "" {
			live = matgateway.NewLive(mats, matgateway.LiveOptions{Listen: liveListen})
			if err := live.Start(ctx); err != nil {
				return err
			}
			defer live.Close()
		}
		svc, err := scalegateway.Start(ctx, client, scalegateway.StartOptions{Listen: listen, TLSListen: tlsListen, Version: Version,
			Diagnostics: diag, Sites: []scalegateway.Site{matgateway.MountWithLive(mats, live)}})
		if err != nil {
			return err
		}
		defer svc.Close()
		healthErr := make(chan error, 1)
		health, err := startHealth(cmd, svc.G.Ready, healthErr)
		if err != nil {
			return err
		}
		defer shutdown(health)
		go func() { // a health listener that dies is logged; the gateway carries on
			if err := <-healthErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Error().Err(err).Msg("the health listener stopped")
			}
		}()
		log.Info().Str("listen", listen).Str("tls_listen", tlsListen).Str("live_listen", liveListen).Str("backend", backend).Msg("serving the YOW gateway")
		select {
		case err := <-svc.Err():
			return fmt.Errorf("YOW listener: %w", err)
		case <-ctx.Done():
			log.Info().Msg("shutting down")
			return nil
		}
	},
}

// startYowInProcess runs the gateway inside the combined `serve` process when a YOW listener is given.
// It returns the function that stops it (nil when no listener was asked for).
func startYowInProcess(ctx context.Context, cmd *cobra.Command, srv *app.Server) (stop func(), err error) {
	listen, _ := cmd.Flags().GetString("yow-listen")
	tlsListen, _ := cmd.Flags().GetString("yow-tls-listen")
	liveListen, _ := cmd.Flags().GetString("yow-live-listen")
	if listen == "" && tlsListen == "" && liveListen == "" {
		return nil, nil
	}
	svc, err := srv.StartYow(ctx, listen, tlsListen, liveListen, Version)
	if err != nil {
		return nil, err
	}
	log.Info().Str("listen", listen).Str("tls_listen", tlsListen).Str("live_listen", liveListen).Msg("serving the YOW gateway")
	return svc.Close, nil
}

func init() {
	serveYowCmd.Flags().String("backend-url", envOr("DEXAFIX_BACKEND_URL", ""), "internal address of the api process, such as http://api:8081")
	serveYowCmd.Flags().String("yow-secret-file", envOr("DEXAFIX_YOW_SECRET_FILE", ""),
		"file with the yow secret the gateway and the api process share, one per line (the first is the one sent); create one with `dexafix secrets service-secret`")
	addYowListenFlags(serveYowCmd)
	addBackendTLSFlags(serveYowCmd)
	addHealthFlag(serveYowCmd)
	serveCmd.AddCommand(serveYowCmd)
	addYowListenFlags(serveCmd)
}
