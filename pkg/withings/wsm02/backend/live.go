package matbackend

import (
	"context"
	"sort"

	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	p "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

// liveHeaders are the X-Yow-* headers that configure and start the mat's live UDP stream: the key
// of its ephemeral binding, the target to send to and the one-shot live command. They go on TLS
// replies only, because the patched header scanner runs on TLS reads only.
func (s *Service) liveHeaders(ctx context.Context, mat matstore.Device, tls bool) []p.Header {
	if !tls || s.LiveTarget == nil || mat.MAC == "" || mat.Secret == "" {
		return nil
	}
	target := s.LiveTarget(ctx)
	if target == "" {
		return nil
	}
	key, err := matlive.LiveKey(mat.MAC, mat.Secret)
	if err != nil {
		return nil
	}
	hs := matlive.CommandHeaders(matlive.ReplyOptions{TLS: true, IncludeLiveConfig: true, Command: matlive.CommandLive, Key: key, Target: target})
	names := make([]string, 0, len(hs))
	for n := range hs {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]p.Header, len(names))
	for i, n := range names {
		out[i] = p.Header{Name: n, Value: hs[n]}
	}
	return out
}
