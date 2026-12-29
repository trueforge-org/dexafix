package matlive

import (
	"maps"
	"net/netip"
	"testing"
)

func TestTheCommandNamesAreTheWireValues(t *testing.T) {
	for cmd, want := range map[Command]string{
		CommandReboot:   "reboot",
		CommandBLE:      "ble",
		CommandLive:     "live",
		CommandClipsOn:  "clips_on",
		CommandClipsOff: "clips_off",
	} {
		if string(cmd) != want {
			t.Errorf("command %q, want %q", cmd, want)
		}
	}
	if HeaderCommand != "X-Yow-Cmd" || HeaderLiveKey != "X-Yow-Live-Key" || HeaderLiveTarget != "X-Yow-Live-Target" {
		t.Errorf("header names: %q, %q, %q", HeaderCommand, HeaderLiveKey, HeaderLiveTarget)
	}
}

func TestCommandHeadersFollowsTheTLSAndLiveConfigRules(t *testing.T) {
	key := Key{0x01, 0x02, 0x03}
	target, err := LiveTarget(netip.MustParseAddr("192.0.2.10"), 8446)
	if err != nil {
		t.Fatal(err)
	}
	keyHex := key.Hex()

	for _, c := range []struct {
		name string
		in   ReplyOptions
		want map[string]string
	}{
		{
			name: "nothing",
			in:   ReplyOptions{},
			want: nil,
		},
		{
			name: "nothing over TLS",
			in:   ReplyOptions{TLS: true},
			want: nil,
		},
		{
			name: "no command goes out over plain HTTP",
			in:   ReplyOptions{Command: CommandReboot},
			want: nil,
		},
		{
			name: "live over plain HTTP sends neither command nor key",
			in:   ReplyOptions{Command: CommandLive, Key: key, Target: target},
			want: nil,
		},
		{
			name: "reboot over TLS",
			in:   ReplyOptions{TLS: true, Command: CommandReboot},
			want: map[string]string{HeaderCommand: "reboot"},
		},
		{
			name: "clips_off is sent alone without live config",
			in:   ReplyOptions{TLS: true, Command: CommandClipsOff, Key: key, Target: target},
			want: map[string]string{HeaderCommand: "clips_off"},
		},
		{
			name: "live over TLS carries the key and target",
			in:   ReplyOptions{TLS: true, Command: CommandLive, Key: key, Target: target},
			want: map[string]string{HeaderCommand: "live", HeaderLiveKey: keyHex, HeaderLiveTarget: target},
		},
		{
			name: "live over TLS without a key sends only the command",
			in:   ReplyOptions{TLS: true, Command: CommandLive, Target: target},
			want: map[string]string{HeaderCommand: "live"},
		},
		{
			name: "live over TLS without a target sends only the command",
			in:   ReplyOptions{TLS: true, Command: CommandLive, Key: key},
			want: map[string]string{HeaderCommand: "live"},
		},
		{
			name: "session reply carries the live config over TLS",
			in:   ReplyOptions{TLS: true, IncludeLiveConfig: true, Key: key, Target: target},
			want: map[string]string{HeaderLiveKey: keyHex, HeaderLiveTarget: target},
		},
		{
			name: "session reply carries the live config beside another command",
			in:   ReplyOptions{TLS: true, IncludeLiveConfig: true, Command: CommandReboot, Key: key, Target: target},
			want: map[string]string{HeaderCommand: "reboot", HeaderLiveKey: keyHex, HeaderLiveTarget: target},
		},
		{
			name: "session reply over plain HTTP never carries the live config",
			in:   ReplyOptions{IncludeLiveConfig: true, Key: key, Target: target},
			want: nil,
		},
		{
			name: "session reply without a key or target has no live headers",
			in:   ReplyOptions{TLS: true, IncludeLiveConfig: true},
			want: nil,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := CommandHeaders(c.in)
			if !maps.Equal(got, c.want) {
				t.Errorf("CommandHeaders = %v, want %v", got, c.want)
			}
		})
	}
}
