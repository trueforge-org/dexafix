// Package app runs the application as one process: a frontend and a backend that talk to each other
// through the internal API over an in-process transport, exactly as two processes would over the
// network.
//
// The two halves are separate packages, and the frontend cannot import the backend (see
// pkg/frontend/boundary_test.go), so this package is the only place that holds both. The split
// deployment (`serve web` and `serve api`) builds each half on its own, see the cmd package.
package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	bodybackend "github.com/trueforge-org/dexafix/pkg/backend/body"
	mainbackend "github.com/trueforge-org/dexafix/pkg/backend/main"
	"github.com/trueforge-org/dexafix/pkg/frontend"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/workers/builtin"
	"github.com/trueforge-org/dexafix/pkg/workers/runner"
)

// Server is the application as one process. Names that both halves have are defined here, so they
// act on the combined process.
type Server struct {
	*frontend.Frontend
	*mainbackend.Backend
	body        *bodybackend.Service // the scans, readings and estimates, in this process
	stopWorkers func()               // stops the workers that run inside this process
	diag        *diagnosticsGroup    // periodic reporters of every component buffer
}

// New builds the combined Server.
//
// The page handlers call the backend (the internal API) through an in-process transport, and the
// public API is served on the same handler, without the load budget of a separate backend. The
// workers run in this process too, as they would in their own containers: they lease jobs from the
// backend through the same internal API, with a secret of their own.
func New(st store.Store) (*Server, error) {
	return NewWithWorkers(st, builtin.Options{})
}

// NewWithWorkers is New with options for the workers; tests point them at fake services.
func NewWithWorkers(st store.Store, wo builtin.Options) (*Server, error) {
	// The body service runs in this process too, and the backend calls it through the same handler,
	// headers and tokens as it would a separate one.
	bodyStore, ok := st.(store.BodyStore)
	if !ok {
		return nil, errors.New("the combined server needs a store that holds the scans and readings too")
	}
	bodyClient, bodySvc := must.Value2(bodybackend.NewInProcess(bodyStore)) // cannot fail: a store, a secret and a key of its own
	b, err := mainbackend.NewBackend(st, append([]mainbackend.Option{mainbackend.WithBody(bodyClient)}, yowBackendOptions(st)...)...)
	if err != nil {
		return nil, err
	}
	b.DisableInternalBudget() // no flood protection between the halves of one process
	secret := randomHex(32)
	b.SetServiceSecrets(secret)
	// One secret per provider, each held by that provider's worker only.
	var groups []mainbackend.WorkerSecrets
	workerSecrets := map[string]string{}
	for _, name := range builtin.Names() {
		workerSecrets[name] = randomHex(32)
		groups = append(groups, mainbackend.WorkerSecrets{Providers: []string{name}, Secrets: []string{workerSecrets[name]}})
	}
	must.Do(b.SetWorkerSecrets(groups...)) // cannot fail: every built-in provider is registered, once
	// Neither call can fail: the address is fixed and valid, and the templates are built into the binary.
	client := must.Value(apiclient.New("http://backend.internal", &http.Client{Transport: apiclient.InProcess(b.InternalHandler())}, secret))
	webDiag := diagnostics.NewBuffer()
	f := must.Value(frontend.NewFrontend(client))
	f.DisableLimits()
	f.SetAPIHandler(b.APIHandler())
	f.SetSocketHandler(b.InternalHandler())
	f.SetDiagnostics(webDiag)
	if err := f.RefreshConfig(context.Background()); err != nil {
		f.Close()
		b.Close()
		return nil, err
	}
	// A setting changed in the backend (the Admin page, a test) reaches the frontend at once.
	b.OnSettingsChange(func() {
		if err := f.RefreshConfig(context.Background()); err != nil {
			log.Error().Err(err).Msg("could not pass the changed settings to the frontend")
		}
	})
	diag := newDiagnosticsGroup()
	diag.add(b.DiagnosticsBuffer(), func(ctx context.Context, batch []diagnostics.Event) error {
		return b.StoreDiagnostics(ctx, diagnostics.Source{Service: diagnostics.ServiceAPI}, batch)
	})
	diag.add(webDiag, client.ReportDiagnostics)
	stop := startEmbeddedWorkers(b, workerSecrets, wo, diag)
	b.RecordDiagnostic(diagnostics.CodeStarted)
	bodySvc.RecordDiagnostic(diagnostics.CodeStarted)
	return &Server{Frontend: f, Backend: b, body: bodySvc, stopWorkers: stop, diag: diag}, nil
}

// startEmbeddedWorkers runs the built-in workers inside this process, one per provider with the
// secret of that provider, talking to the backend over the in-process transport. It returns a
// function that stops them and waits.
func startEmbeddedWorkers(b *mainbackend.Backend, secrets map[string]string, wo builtin.Options, diag *diagnosticsGroup) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for name, secret := range secrets {
		// None of this can fail: the address is fixed and valid, and every built-in provider is known.
		wc := must.Value(workerapi.New("http://backend.internal", &http.Client{Transport: apiclient.InProcess(b.InternalHandler())}, secret))
		buf := diagnostics.NewBuffer()
		diag.add(buf, wc.ReportDiagnostics)
		r := runner.New(wc, runner.Options{ID: "embedded-" + name, Concurrency: 2, ConfigEvery: 5 * time.Second, Diagnostics: buf})
		must.Do(builtin.Register(r, []string{name}, wo))
		wg.Add(1)
		go func() {
			defer wg.Done()
			must.Do(r.Run(ctx)) // fails only for no handlers or a refused secret, and neither is possible here
		}()
	}
	return func() { cancel(); wg.Wait() }
}

// SetVersion sets the version both halves report.
func (s *Server) SetVersion(v string) {
	s.Frontend.Version, s.Backend.Version = v, v
	s.body.SetVersion(v)
}

// Close stops the background jobs of both halves and the HTTPS and HTTP/3 servers. Call it after
// the HTTP server has been shut down.
func (s *Server) Close() {
	if s.stopWorkers != nil {
		s.stopWorkers() // first: they call the backend
	}
	s.Backend.Close()
	s.Frontend.Close()
	s.body.RecordDiagnostic(diagnostics.CodeStopped)
	s.Backend.RecordDiagnostic(diagnostics.CodeStopped)
	if s.diag != nil {
		s.diag.stop()
	}
}

// WrapListener wraps the listener of the pages.
func (s *Server) WrapListener(ln net.Listener) net.Listener { return s.Frontend.WrapListener(ln) }

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b) // never fails: since Go 1.24 a broken random source ends the program
	return hex.EncodeToString(b)
}
