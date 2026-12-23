package cmd

import (
	"crypto/tls"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/trueforge-org/dexafix/pkg/shared/tlsutil"
)

// tlsVersions are the values of --tls-min and --tls-max.
var tlsVersions = map[string]uint16{
	"1.0": tls.VersionTLS10, "1.1": tls.VersionTLS11, "1.2": tls.VersionTLS12, "1.3": tls.VersionTLS13,
}

var tlsCheckCmd = &cobra.Command{
	Use:   "tls-check <host[:port]>",
	Short: "Check that a TLS server is small and simple enough for a firmware client (a YOW scale)",
	Long: `Connect to a TLS server the way a firmware scale does and print what it sent: TLS 1.2, only the P-256
curve, an AES-GCM suite, and no certificate verification (the scale does not verify either). It prints
the key type, the chain length, the certificate sizes and the largest handshake record.

It exits non-zero when the key is not ECDSA P-256, the chain is longer than --max-chain, or a
handshake record is larger than --max-record. The port defaults to 443. Nothing is sent but the
handshake.`,
	Example: `dexafix tls-check yow.example.com
dexafix tls-check 192.168.1.10:8443 --max-record 4096 --max-chain 2`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		key, _ := cmd.Flags().GetString("key")
		if key != "p256" {
			return fmt.Errorf("tls-check: --key must be p256, not %q", key)
		}
		maxRecord, _ := cmd.Flags().GetInt("max-record")
		maxChain, _ := cmd.Flags().GetInt("max-chain")
		if maxRecord < 1 || maxChain < 1 {
			return fmt.Errorf("tls-check: --max-record and --max-chain must be at least 1")
		}
		minV, maxV, err := tlsVersionFlags(cmd)
		if err != nil {
			return err
		}
		timeout, _ := cmd.Flags().GetDuration("timeout")
		rep, err := tlsutil.Check(cmd.Context(), args[0], tlsutil.CheckOptions{
			MaxRecord: maxRecord, MaxChain: maxChain, MinVersion: minV, MaxVersion: maxV, Timeout: timeout,
		})
		if err != nil {
			return fmt.Errorf("tls-check: %w", err)
		}
		out := cmd.OutOrStdout()
		key2 := rep.KeyType
		if rep.Curve != "" {
			key2 += " " + rep.Curve
		}
		fmt.Fprintf(out, "address:         %s\n", rep.Address)
		fmt.Fprintf(out, "tls version:     %s\n", rep.TLSVersion)
		fmt.Fprintf(out, "cipher suite:    %s\n", rep.CipherSuite)
		fmt.Fprintf(out, "key:             %s\n", key2)
		fmt.Fprintf(out, "chain length:    %d\n", rep.ChainLength)
		sizes := make([]string, len(rep.CertSizes))
		for i, n := range rep.CertSizes {
			sizes[i] = fmt.Sprintf("%d", n)
		}
		fmt.Fprintf(out, "certificates:    %s bytes\n", strings.Join(sizes, ", "))
		fmt.Fprintf(out, "largest record:  %d bytes (limit %d)\n", rep.MaxRecord, maxRecord)
		if len(rep.Problems) == 0 {
			fmt.Fprintln(out, "result:          ok")
			return nil
		}
		for _, p := range rep.Problems {
			fmt.Fprintln(out, "problem:        ", p)
		}
		cmd.SilenceUsage = true
		return fmt.Errorf("tls-check: %d problem(s)", len(rep.Problems))
	},
}

func tlsVersionFlags(cmd *cobra.Command) (minV, maxV uint16, err error) {
	for _, f := range []string{"tls-min", "tls-max"} {
		s, _ := cmd.Flags().GetString(f)
		v, ok := tlsVersions[s]
		if !ok {
			return 0, 0, fmt.Errorf("tls-check: --%s must be 1.0, 1.1, 1.2 or 1.3, not %q", f, s)
		}
		if f == "tls-min" {
			minV = v
		} else {
			maxV = v
		}
	}
	if minV > maxV {
		return 0, 0, fmt.Errorf("tls-check: --tls-min is higher than --tls-max")
	}
	return minV, maxV, nil
}

func init() {
	f := tlsCheckCmd.Flags()
	f.Int("max-record", 4096, "the largest TLS record (payload bytes) the server may send during the handshake")
	f.String("key", "p256", "the key type required (only p256: ECDSA on the P-256 curve)")
	f.Int("max-chain", 2, "the most certificates the server may send (leaf plus one intermediate)")
	f.String("tls-min", "1.2", "lowest TLS version to offer: 1.0, 1.1, 1.2 or 1.3")
	f.String("tls-max", "1.2", "highest TLS version to offer: 1.0, 1.1, 1.2 or 1.3")
	f.Duration("timeout", 10*time.Second, "give up after this long")
	RootCmd.AddCommand(tlsCheckCmd)
}
