package matlive

// The response header names that carry the live stream and the remote commands (tls_http_read.c,
// hub.py _cmd_headers; see docs/developer/38-wsm02-extras-protocol.md).
const (
	HeaderCommand    = "X-Yow-Cmd"
	HeaderLiveKey    = "X-Yow-Live-Key"
	HeaderLiveTarget = "X-Yow-Live-Target"
)

// Command is a value of X-Yow-Cmd. The mat matches the whole value, ignoring case.
type Command string

// The X-Yow-Cmd values the reference hub sends.
const (
	CommandReboot   Command = "reboot"    // build 103+; ends the sync and reboots
	CommandBLE      Command = "ble"       // build 103+; ends the sync and opens the Bluetooth window
	CommandLive     Command = "live"      // build 104+; starts the UDP stream from the live target
	CommandClipsOn  Command = "clips_on"  // build 109+; allows one snoring clip recorder
	CommandClipsOff Command = "clips_off" // build 109+; stops the snoring clip recorder
)

// ReplyOptions describes one reply to an authenticated mat request and what the hub wants to put
// on it.
type ReplyOptions struct {
	// TLS is whether the reply is on the encrypted port. The mat's header scanner runs on TLS
	// reads only, so a plain HTTP reply gets no header and a queued command must stay queued.
	TLS bool
	// IncludeLiveConfig is set on the reply to /session action=new, which always carries the
	// live key and target.
	IncludeLiveConfig bool
	// Command is a queued one-shot X-Yow-Cmd value, or empty.
	Command Command
	// Key is the mat's live key. A zero key leaves the two live headers out.
	Key Key
	// Target is the encoded X-Yow-Live-Target value from LiveTarget. An empty target leaves the
	// two live headers out.
	Target string
}

// CommandHeaders returns the X-Yow-* headers for one reply, or nil when there are none. Nothing
// is sent without TLS. X-Yow-Live-Key and X-Yow-Live-Target go together, only when
// IncludeLiveConfig is set or Command is CommandLive, and only with a non-zero key and a
// non-empty target.
func CommandHeaders(o ReplyOptions) map[string]string {
	if !o.TLS {
		return nil
	}
	headers := map[string]string{}
	if o.Command != "" {
		headers[HeaderCommand] = string(o.Command)
	}
	if (o.IncludeLiveConfig || o.Command == CommandLive) && !o.Key.IsZero() && o.Target != "" {
		headers[HeaderLiveKey] = o.Key.Hex()
		headers[HeaderLiveTarget] = o.Target
	}
	if len(headers) == 0 {
		return nil
	}
	return headers
}
