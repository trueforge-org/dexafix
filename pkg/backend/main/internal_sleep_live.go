package mainbackend

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	matproto "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
)

const (
	settingWSM02LiveTarget   = "wsm02_live_target"
	maxSleepLiveBody         = 8 << 10
	maxSleepLiveSubscribers  = 16
	sleepLiveSubscriberQueue = 64
)

// sleepLive is the bounded in-memory sink of accepted live frames. A consumer (a WebSocket or a
// per-minute aggregate later) subscribes and gets frames without blocking the gateway's route;
// when it falls behind its frames are dropped and counted. Nothing is stored long-term.
type sleepLive struct {
	mu      sync.Mutex
	subs    map[*sleepLiveSub]struct{}
	dropped atomic.Uint64
}

type sleepLiveSub struct {
	ch chan matapi.LiveFrame
}

func newSleepLive() *sleepLive {
	return &sleepLive{subs: map[*sleepLiveSub]struct{}{}}
}

func (l *sleepLive) subscribe() (<-chan matapi.LiveFrame, func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.subs) >= maxSleepLiveSubscribers {
		return nil, func() {}
	}
	sub := &sleepLiveSub{ch: make(chan matapi.LiveFrame, sleepLiveSubscriberQueue)}
	l.subs[sub] = struct{}{}
	var once sync.Once
	return sub.ch, func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if _, ok := l.subs[sub]; ok {
				delete(l.subs, sub)
				close(sub.ch)
			}
		})
	}
}

func (l *sleepLive) publish(f matapi.LiveFrame) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for sub := range l.subs {
		select {
		case sub.ch <- f:
		default:
			l.dropped.Add(1)
		}
	}
}

// SubscribeSleepLive gives a consumer the accepted live frames of the Sleep mats until it calls the
// returned stop function. Deliveries never block: at most 64 frames are kept for one consumer and
// others are dropped. A nil channel means all 16 places are taken.
func (s *Backend) SubscribeSleepLive() (<-chan matapi.LiveFrame, func()) {
	if s.sleepLive == nil {
		return nil, func() {}
	}
	return s.sleepLive.subscribe()
}

// initSleepLive prepares the live-frame sink and gives the mat service the admin setting that
// tells a mat where to send its live stream. It runs once when the backend is built.
func (s *Backend) initSleepLive() {
	s.sleepLive = newSleepLive()
	s.sleepCalib = newSleepCalibrationManager()
	if s.yow != nil && s.yow.mats != nil {
		s.yow.mats.LiveTarget = s.sleepLiveTarget
		s.yow.mats.Calibration = s.sleepCalibrationReply
	}
}

// sleepLiveTargetValue reads and normalises wsm02_live_target: the IPv4:port the mat is told to
// send its live stream to. An empty or invalid value means the live stream is off (not an error).
func (s *Backend) sleepLiveTargetValue(ctx context.Context) (string, error) {
	raw, err := s.settingValue(ctx, settingWSM02LiveTarget)
	if err != nil || raw == "" {
		return "", err
	}
	ip, port, err := matlive.ParseLiveTarget(raw)
	if err != nil {
		return "", nil
	}
	return must.Value(matlive.LiveTarget(ip, port)), nil // ParseLiveTarget checked what LiveTarget needs
}

// sleepLiveTarget reads wsm02_live_target for the mat service. It is read per login so an Admin
// change applies at the next check-in.
func (s *Backend) sleepLiveTarget(ctx context.Context) string {
	target, err := s.sleepLiveTargetValue(ctx)
	if err != nil {
		return ""
	}
	return target
}

func (s *Backend) mountSleepLive(mux *http.ServeMux) {
	mux.HandleFunc("POST "+matapi.PathLiveFrame, s.internalSleepLive)
}

// internalSleepLive accepts one frame the gateway authenticated and decodes for a mat. It sits
// behind the yow secret door, validates the DTO again and publishes it to the live sink.
func (s *Backend) internalSleepLive(w http.ResponseWriter, r *http.Request) {
	if s.yow == nil || s.yow.mats == nil {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	if !s.cfg().wsm02.Enabled {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	var in matapi.LiveFrame
	if decodeLimited(w, r, maxSleepLiveBody, &in) != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid live frame")
		return
	}
	mac, ok := matproto.NormalizeMAC(in.Mat)
	if !ok {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid live frame")
		return
	}
	if in.Frame.Version != matlive.Version1 && in.Frame.Version != matlive.Version2 {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid live frame")
		return
	}
	in.Mat = mac
	if in.At == 0 {
		in.At = time.Now().UnixMilli()
	}
	ctx := r.Context()
	if mat, err := s.yow.mats.DeviceByMAC(ctx, mac); err == nil {
		s.yow.mats.ObserveBed(mat.DeviceID, !in.Frame.Flags.InBed && !in.Frame.Flags.StockInBed, time.UnixMilli(in.At))
	}
	s.recordCalibrationFrame(ctx, in)
	s.sleepLive.publish(in)
	internalJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
