// Command yowsim runs a simulated YOW client against a running server, for manual checks
// (design section 23). It is not part of the dexafix binary.
//
//	go run ./tools/yowsim scale --url http://127.0.0.1:8080 --model WBS13 --secret-file scale.secret --scenario weighin.json
//	go run ./tools/yowsim bridge --invitation-file invitation.json --model WBS13 --secret-file scale.secret
//	go run ./tools/yowsim wpp --listen 127.0.0.1:7000 --model WBS13 --record scale.jsonl
//
// bridge pairs with the invitation of the server's bridge page (also read from the environment
// variable YOWSIM_INVITATION) and answers the server's commands until it is interrupted; then it
// prints what was done to the simulated scale.
//
// wpp is the other side: a Bluetooth LE or Classic scale that speaks its byte protocol over TCP
// (package wppsim), for a bridge program without Bluetooth. WBS03 and WBS02 (WS-30, WS-50) are
// Classic, and --classic makes a WBS06 the Body on firmware 551. It prints the address it listens on and serves
// until it is interrupted; then it prints what the scale holds. --record writes what it received,
// and the fault flags make it fail on purpose. Its secret is a fixed simulated one unless one is given.
//
// The secret never goes on the command line: --secret-file names a file, or the environment
// variable YOWSIM_SECRET holds it. The result is printed as JSON; the exit status is 0 when the run
// found no problem, 1 when it did, 2 for a usage error.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/signal"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/bridgesim"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/wppsim"
)

var exit = os.Exit

// interrupt is the context of the bridge and of the scale: it ends with Ctrl-C.
var interrupt = func() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt)
}

func main() { exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

const usage = "usage: yowsim scale --url URL --model MODEL [--scenario FILE] [--secret-file FILE] [flags]\n" +
	"       yowsim bridge --invitation-file FILE [--model MODEL] [--secret-file FILE] [flags]\n" +
	"       yowsim wpp --listen ADDR [--model MODEL] [--record FILE] [flags]\n"

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "scale":
		return scale(args[1:], stdout, stderr)
	case "bridge":
		return bridge(args[1:], stdout, stderr)
	case "wpp":
		return wpp(args[1:], stdout, stderr)
	}
	fmt.Fprintf(stderr, "yowsim: unknown command %q\n%s", args[0], usage)
	return 2
}

func scale(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("scale", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		rawURL     = fs.String("url", "", "base URL of the server, http or https (required)")
		model      = fs.String("model", "WBS13", "scale model: WBS08 (synthetic), WBS13, WBS05, WBS05S, WBS04, WBS06, WS30 or WS50")
		mac        = fs.String("mac", "24:E4:2F:12:34:56", "MAC address of the scale")
		secretFile = fs.String("secret-file", "", "file with the scale secret (else the environment variable YOWSIM_SECRET)")
		scenario   = fs.String("scenario", "", "scenario JSON file (default: login and one weigh-in)")
		seed       = fs.Uint64("seed", 1, "seed of the random values")
		firmware   = fs.Int("firmware", 0, "firmware number sent as currentfw (default: the model's)")
		chunked    = fs.Bool("chunked", false, "send request bodies chunked")
		dup        = fs.Bool("dup-headers", false, "repeat a header (and the trailer)")
		trailers   = fs.Bool("trailers", false, "send a trailer (with --chunked)")
		small      = fs.Int("small-writes", 0, "write requests in pieces of this many bytes")
		retries    = fs.Int("retries", 1, "tries again after a transport failure")
	)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "yowsim: %v\n", err)
		return 2
	}
	m, err := scalesim.ParseModel(*model)
	if err != nil {
		return fail(err)
	}
	u, err := url.Parse(*rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return fail(fmt.Errorf("--url %q is not an http or https URL", *rawURL))
	}
	secret, err := readSecret(*secretFile)
	if err != nil {
		return fail(err)
	}
	sc := scalesim.DefaultScenario()
	if *scenario != "" {
		data, err := os.ReadFile(*scenario)
		if err != nil {
			return fail(err)
		}
		if sc, err = scalesim.ParseScenario(data); err != nil {
			return fail(err)
		}
	}
	s, err := scalesim.New(m, *mac, secret)
	if err != nil {
		return fail(err)
	}
	s.Host, s.Transport, s.Seed = u.Hostname(), u.Scheme, *seed
	if *firmware != 0 {
		s.Firmware = *firmware
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	c, err := s.NewClient(net.JoinHostPort(u.Hostname(), port), scalesim.ClientOptions{
		Chunked: *chunked, DuplicateHeaders: *dup, Trailers: *trailers, WriteSize: *small, Retries: *retries})
	if err != nil {
		return fail(err)
	}
	defer c.Close()
	res, runErr := s.Run(context.Background(), c, sc)
	if res != nil {
		out, _ := json.MarshalIndent(res, "", "  ")
		fmt.Fprintf(stdout, "%s\n", out)
	}
	if runErr != nil {
		fmt.Fprintf(stderr, "yowsim: %v\n", runErr)
		return 1
	}
	if res.Err() != nil {
		fmt.Fprintf(stderr, "yowsim: %d problem(s)\n", len(res.Problems))
		return 1
	}
	return 0
}

func bridge(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bridge", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		invitationFile = fs.String("invitation-file", "", "file with the pairing invitation (else the environment variable YOWSIM_INVITATION)")
		model          = fs.String("model", "WBS13", "scale model: WBS13, WBS05, WBS05S, WBS04, WBS06, WS30 or WS50")
		mac            = fs.String("mac", "24:E4:2F:12:34:56", "MAC address of the scale")
		secretFile     = fs.String("secret-file", "", "file with the scale secret, 16 hex digits (else the environment variable YOWSIM_SECRET)")
		flashed        = fs.Bool("flashed", false, "the scale already runs YOW firmware")
	)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	fail := func(code int, err error) int {
		fmt.Fprintf(stderr, "yowsim: %v\n", err)
		return code
	}
	m, err := scalesim.ParseModel(*model)
	if err != nil {
		return fail(2, err)
	}
	invitation := []byte(os.Getenv("YOWSIM_INVITATION"))
	if *invitationFile != "" {
		if invitation, err = os.ReadFile(*invitationFile); err != nil {
			return fail(2, err)
		}
	}
	if len(invitation) == 0 {
		return fail(2, errors.New("no invitation: use --invitation-file or the environment variable YOWSIM_INVITATION"))
	}
	secret, err := readSecret(*secretFile)
	if err != nil {
		return fail(2, err)
	}
	s, err := scalesim.New(m, *mac, secret)
	if err != nil {
		return fail(2, err)
	}
	sim := bridgesim.New(s)
	if *flashed {
		sim.SetFirmware(s.Firmware)
	}
	sim.Logf = func(format string, args ...any) { fmt.Fprintf(stderr, format+"\n", args...) }
	ctx, stop := interrupt()
	defer stop()
	if err := sim.Pair(ctx, invitation); err != nil {
		return fail(1, err)
	}
	err = sim.Run(ctx)
	device := sim.Device()
	device.Password = "" // never printed
	out, _ := json.MarshalIndent(device, "", "  ")
	fmt.Fprintf(stdout, "%s\n", out)
	if !errors.Is(err, context.Canceled) {
		return fail(1, err)
	}
	return 0
}

func wpp(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("wpp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		listen      = fs.String("listen", "127.0.0.1:0", "TCP address the simulated scale listens on")
		model       = fs.String("model", "WBS13", "scale model: "+strings.Join(wppsim.Models, ", "))
		mac         = fs.String("mac", "", "MAC address of the scale (default: a simulated one)")
		secretFile  = fs.String("secret-file", "", "file with the scale secret, 16 hex digits (else YOWSIM_SECRET, else a simulated one)")
		firmware    = fs.Int("firmware", 0, "running firmware version (default: the model's stock one)")
		target      = fs.Int("target", 0, "version after an update (default: YOW's for the model)")
		mtu         = fs.Int("mtu", 0, "ATT MTU of a Bluetooth LE link (default 247)")
		classic     = fs.Bool("classic", false, "a WBS06 on stock firmware 551, over Bluetooth Classic (WBS03 and WBS02 are Classic anyway)")
		maxWrite    = fs.Int("max-write", 0, "fault: the largest write of a Classic link (default 516)")
		noEcho      = fs.Bool("no-reset-echo", false, "fault: a Classic scale does not echo the reset")
		dropProbe   = fs.Bool("drop-first-probe", false, "fault: a Classic scale leaves the first identity probe of each link unanswered")
		record      = fs.String("record", "", "file for what the scale receives and does, one JSON object per line")
		errorCmd    = fs.Uint("error", 0, "fault: answer this command with an error frame")
		wrongReply  = fs.Uint("wrong-reply", 0, "fault: answer this command with another command number")
		disconnect  = fs.Int("disconnect-after", 0, "fault: drop the link once this many bytes of an update arrived")
		dropAck     = fs.Int("drop-ack", 0, "fault: leave out this acknowledgment of an update (the first is 1)")
		unsupported = fs.Bool("unsupported", false, "fault: probe an identity no bridge supports")
		fragment    = fs.Int("fragment", 0, "fault: send notifications in pieces of this many bytes")
	)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	fail := func(code int, err error) int {
		fmt.Fprintf(stderr, "yowsim: %v\n", err)
		return code
	}
	if *errorCmd > 0xFFFF || *wrongReply > 0xFFFF {
		return fail(2, errors.New("a command number has 16 bits"))
	}
	o := wppsim.Options{Model: *model, MAC: *mac, Firmware: *firmware, Target: *target, MTU: *mtu, Classic: *classic, MaxWrite: *maxWrite,
		Faults: wppsim.Faults{ErrorCommand: uint16(*errorCmd), WrongReplyCommand: uint16(*wrongReply),
			DisconnectAfter: *disconnect, DropAck: *dropAck, Unsupported: *unsupported, Fragment: *fragment,
			NoResetEcho: *noEcho, DropProbe: *dropProbe}}
	var err error
	if *secretFile != "" || os.Getenv("YOWSIM_SECRET") != "" {
		if o.Secret, err = readSecret(*secretFile); err != nil {
			return fail(2, err)
		}
	}
	if *record != "" {
		f, err := os.OpenFile(*record, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return fail(2, err)
		}
		defer f.Close()
		o.Record = f
	}
	s, err := wppsim.New(o)
	if err != nil {
		return fail(2, err)
	}
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		return fail(1, err)
	}
	ctx, stop := interrupt()
	defer stop()
	defer context.AfterFunc(ctx, func() { _ = l.Close() })()
	fmt.Fprintf(stdout, "listening on %s\n", l.Addr())
	if err := serveScale(s, l); err != nil {
		return fail(1, err)
	}
	state := s.State()
	state.Password = "" // never printed
	out, _ := json.MarshalIndent(state, "", "  ")
	fmt.Fprintf(stdout, "%s\n", out)
	return 0
}

// serveScale is a variable so that a test can make the listener fail.
var serveScale = (*wppsim.Scale).Serve

func readSecret(file string) (string, error) {
	if file == "" {
		if s := os.Getenv("YOWSIM_SECRET"); s != "" {
			return s, nil
		}
		return "", errors.New("no secret: use --secret-file or the environment variable YOWSIM_SECRET")
	}
	b, err := os.ReadFile(file)
	return strings.TrimSpace(string(b)), err
}
