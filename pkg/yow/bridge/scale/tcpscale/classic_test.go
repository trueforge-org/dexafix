package tcpscale_test

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale/tcpscale"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/wppsim"
)

// Every Classic model of the simulator goes through the whole of a session: the reset and the
// probe, the settings, and the update in packets of the serial stream.
func TestASessionSetsUpEveryClassicScaleOfTheSimulator(t *testing.T) {
	for name, o := range map[string]wppsim.Options{
		"WS-30":                  {Model: "WBS03"},
		"WS-50":                  {Model: "WBS02"},
		"Body on 551":            {Model: "WBS06", Classic: true},
		"WS-30 in pieces":        {Model: "WBS03", Faults: wppsim.Faults{Fragment: 7}},
		"WS-30 without the echo": {Model: "WBS03", Faults: wppsim.Faults{NoResetEcho: true}},
		"WS-30 first silent":     {Model: "WBS03", Faults: wppsim.Faults{DropProbe: true}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			sim, err := wppsim.New(o)
			if err != nil {
				t.Fatal(err)
			}
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			served := make(chan error)
			go func() { served <- sim.Serve(l) }()
			t.Cleanup(func() { _ = l.Close(); <-served })
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()

			backend := tcpscale.New(l.Addr().String())
			var found scale.Candidate
			if err := backend.Scan(ctx, func(c scale.Candidate) { found = c }); err != nil {
				t.Fatal(err)
			}
			connect := func() *scale.Session {
				t.Helper()
				timings := scale.DefaultTimings()
				timings.ClassicResetWait, timings.ClassicProbeFirst = 200*time.Millisecond, 500*time.Millisecond
				s, err := scale.New(found.ModelCandidate, scale.Options{Timings: &timings})
				if err != nil {
					t.Fatal(err)
				}
				link, err := backend.Connect(ctx, found.DeviceID, s.Receive, s.Disconnected)
				if err != nil {
					t.Fatal(err)
				}
				s.Attach(link)
				t.Cleanup(func() { _ = s.Close() })
				id, err := s.Probe(ctx)
				if err != nil || !id.Supported || id.Model != o.Model || id.Transport != "classic" {
					t.Fatal(id, err)
				}
				return s
			}
			s := connect()
			if _, err := s.Install(ctx, make([]byte, 5000), func(string, int, int) {}); err != nil {
				t.Fatal(err)
			}
			s = connect() // the scale restarted
			if st := sim.State(); st.ImageSize != 5000 {
				t.Fatalf("%+v", st)
			}
			if o.Classic {
				return // a Body is only updated over Classic
			}
			if _, err := s.SetServer(ctx, "scales.example.com", "http"); err != nil {
				t.Fatal(err)
			}
			if joined, err := s.ConnectWifi(ctx, "Home", "wifi-password"); err != nil || joined.JoinStatus != "success" || !joined.StoredSSIDMatches {
				t.Fatal(joined, err)
			}
			if _, err := s.CompleteSetup(ctx); err != nil {
				t.Fatal(err)
			}
			if st := sim.State(); st.ServerHost != "scales.example.com" || !st.SetupComplete {
				t.Fatalf("%+v", st)
			}
		})
	}
}
