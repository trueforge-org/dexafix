// Command yowsim runs a simulated YOW client against a running server, for manual checks
// (design section 23). It is not part of the dexafix binary.
//
//	go run ./tools/yowsim scale --url http://127.0.0.1:8080 --model WBS13 --secret-file scale.secret --scenario weighin.json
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
	"strings"

	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/scalesim"
)

var exit = os.Exit

func main() { exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

const usage = "usage: yowsim scale --url URL --model MODEL [--scenario FILE] [--secret-file FILE] [flags]\n"

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "scale":
		return scale(args[1:], stdout, stderr)
	case "bridge":
		fmt.Fprintln(stderr, "yowsim: the bridge simulator comes with the bridge broker (step 6)")
		return 2
	}
	fmt.Fprintf(stderr, "yowsim: unknown command %q\n%s", args[0], usage)
	return 2
}

func scale(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("scale", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		rawURL     = fs.String("url", "", "base URL of the server, http or https (required)")
		model      = fs.String("model", "WBS13", "scale model: WBS13, WBS05, WBS05S, WBS04, WBS06, WS30 or WS50")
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
