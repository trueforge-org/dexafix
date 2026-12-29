package matgateway

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/gateway"
	scalegateway "github.com/trueforge-org/dexafix/pkg/withings/gateway"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	"github.com/trueforge-org/dexafix/pkg/withings/wsm02/livehub"
	matproto "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
)

// DefaultLiveTTL is how long a binding armed by a mat's TLS reply accepts its live frames. A mat
// sends without another command for 15 seconds; the hub keeps the stream alive with START packets
// while the binding lasts.
const DefaultLiveTTL = 30 * time.Second

// MaxLiveHold is the longest binding a reply can ask for with LiveSeconds.
const MaxLiveHold = 10 * time.Minute

const (
	defaultLiveQueue   = 256
	defaultLiveWorkers = 1
	defaultLiveTick    = time.Second
	liveCallTimeout    = 5 * time.Second
)

// LiveOptions configure the UDP listener and forwarder of the live stream.
type LiveOptions struct {
	// Listen is the UDP address to bind, such as ":8446"; empty means Start binds nothing.
	Listen string
	// TTL is how long a binding from a TLS reply lasts (DefaultLiveTTL).
	TTL time.Duration
	// Queue is how many accepted frames may wait for the api; more are dropped (256).
	Queue int
	// Workers is the number of goroutines that send frames to the api (1, keeping their order).
	Workers int
	// MaxMats bounds the armed mats and the keys kept in memory (livehub.DefaultMaxMats).
	MaxMats int
	// MatPort is the port control packets go to on the mat's address (livehub default, 8446).
	MatPort uint16
	// Tick is how often START packets and expired bindings are checked (1 s).
	Tick time.Duration
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

type liveBinding struct {
	keyHex string
	until  time.Time
}

// Live is the Sleep mats' UDP live-stream endpoint of the gateway. It keeps the ephemeral keys it
// learns from the api's TLS replies in memory only, expires them, authenticates frames with livehub
// and forwards accepted frames to the api through matapi.Client. It never logs a key or a target.
type Live struct {
	client *matapi.Client
	o      LiveOptions
	now    func() time.Time
	hub    *livehub.Hub
	udp    *gateway.UDP

	mu       sync.Mutex
	bindings map[string]liveBinding
	byKey    map[string]string
	conn     *net.UDPConn
	cancel   context.CancelFunc
	started  bool

	queue     chan matapi.LiveFrame
	workers   sync.WaitGroup
	loop      sync.WaitGroup
	closeOnce sync.Once
	errs      chan error

	dropped, forwarded, failed atomic.Uint64
}

// LiveStats are the counters of a running live endpoint.
type LiveStats struct {
	Dropped, Forwarded, Failed uint64
	Bindings                   int
	Armed                      int
	UDP                        gateway.UDPStats
}

// NewLive returns a live endpoint that has no socket yet. The key bindings are empty.
func NewLive(c *matapi.Client, o LiveOptions) *Live {
	if o.TTL <= 0 {
		o.TTL = DefaultLiveTTL
	}
	if o.Queue <= 0 {
		o.Queue = defaultLiveQueue
	}
	if o.Workers <= 0 {
		o.Workers = defaultLiveWorkers
	}
	if o.MaxMats <= 0 {
		o.MaxMats = livehub.DefaultMaxMats
	}
	if o.Tick <= 0 {
		o.Tick = defaultLiveTick
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	l := &Live{client: c, o: o, now: o.Now, bindings: map[string]liveBinding{}, byKey: map[string]string{},
		queue: make(chan matapi.LiveFrame, o.Queue), errs: make(chan error, 1)}
	l.udp = gateway.NewUDP(gateway.UDPOptions{Handle: l.handleDatagram, MaxDatagram: matlive.FrameSize})
	l.hub = livehub.New(livehub.Options{
		Send:    func(to netip.AddrPort, packet []byte) error { return l.udp.Send(to, packet) },
		OnFrame: l.onFrame,
		Now:     o.Now,
		MaxMats: o.MaxMats,
		MatPort: o.MatPort,
	})
	return l
}

// MountWithLive is Mount with the live stream observing the api's replies for ephemeral keys. l may
// be nil (then it is Mount).
func MountWithLive(c *matapi.Client, l *Live) scalegateway.Site {
	return mount(c, l)
}

// Start binds the UDP listener at o.Listen and starts the control-packet loop and forwarders. It
// returns when the listener is bound; stop it with Close.
func (l *Live) Start(ctx context.Context) error {
	if l.o.Listen == "" {
		return nil
	}
	l.mu.Lock()
	if l.started {
		l.mu.Unlock()
		return errors.New("matgateway: the live listener is already started")
	}
	l.mu.Unlock()
	addr, err := net.ResolveUDPAddr("udp", l.o.Listen)
	if err != nil {
		return err
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	l.mu.Lock()
	l.started = true
	l.conn = conn
	l.cancel = cancel
	l.mu.Unlock()
	for range l.o.Workers {
		l.workers.Add(1)
		go l.work(ctx)
	}
	l.loop.Add(1)
	go func() {
		defer l.loop.Done()
		gateway.Every(ctx, l.o.Tick, func(context.Context) { l.tick() })
	}()
	l.loop.Add(1)
	go func() {
		defer l.loop.Done()
		if err := l.udp.Serve(conn); err != nil {
			l.reportErr(err)
		}
	}()
	return nil
}

// Addr is the address the UDP listener bound, or nil before Start.
func (l *Live) Addr() net.Addr {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.conn == nil {
		return nil
	}
	return l.conn.LocalAddr()
}

// Err delivers the first unexpected error of the UDP listener.
func (l *Live) Err() <-chan error { return l.errs }

func (l *Live) reportErr(err error) {
	log.Error().Err(err).Msg("the live UDP listener stopped")
	l.errs <- err
}

// Close stops the listener, disarms the mats that are still bound and waits for the goroutines.
// It may be called more than once.
func (l *Live) Close() {
	l.closeOnce.Do(func() {
		l.mu.Lock()
		cancel := l.cancel
		var ids []string
		if l.started {
			now := l.now()
			for id, b := range l.bindings {
				if now.Before(b.until) {
					ids = append(ids, id)
				}
			}
		}
		l.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		for _, id := range ids {
			l.hub.Disarm(id)
		}
		l.udp.Close()
		l.workers.Wait()
		l.loop.Wait()
	})
}

// Stats returns the counters and the number of bindings that are still live.
func (l *Live) Stats() LiveStats {
	now := l.now()
	l.mu.Lock()
	l.purgeLocked(now)
	n := len(l.bindings)
	l.mu.Unlock()
	return LiveStats{Dropped: l.dropped.Load(), Forwarded: l.forwarded.Load(), Failed: l.failed.Load(),
		Bindings: n, Armed: l.hub.Armed(), UDP: l.udp.Stats()}
}

func (l *Live) tick() {
	now := l.now()
	l.mu.Lock()
	l.purgeLocked(now)
	l.mu.Unlock()
	l.hub.Tick()
}

func (l *Live) purgeLocked(now time.Time) {
	for id, b := range l.bindings {
		if !now.Before(b.until) {
			delete(l.bindings, id)
			if l.byKey[b.keyHex] == id {
				delete(l.byKey, b.keyHex)
			}
		}
	}
}

func (l *Live) arm(id string, key matlive.Key, until time.Time) {
	now := l.now()
	if !until.After(now) {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.purgeLocked(now)
	if _, exists := l.bindings[id]; !exists && len(l.bindings) >= l.o.MaxMats {
		return
	}
	if err := l.hub.Arm(id, key, until); err != nil {
		return
	}
	keyHex := key.Hex()
	if old, ok := l.bindings[id]; ok && old.keyHex != keyHex && l.byKey[old.keyHex] == id {
		delete(l.byKey, old.keyHex)
	}
	l.bindings[id] = liveBinding{keyHex: keyHex, until: until}
	l.byKey[keyHex] = id
}

// observe arms the live stream from a TLS reply that carries the key, target and live command (or
// is a new session reply carrying the key and target), and applies the calibration control packets
// the api attached to the same authenticated reply. Plain HTTP replies and refusals arm nothing and
// send no control packet.
func (l *Live) observe(r *gateway.Request, p *matproto.Request, resp matapi.Response) {
	if !r.Secure || resp.Status != http.StatusOK || !matReplyOK(resp.Body) {
		return
	}
	var keyText, target, cmd string
	for _, h := range resp.Headers {
		switch {
		case strings.EqualFold(h.Name, matlive.HeaderLiveKey):
			keyText = h.Value
		case strings.EqualFold(h.Name, matlive.HeaderLiveTarget):
			target = h.Value
		case strings.EqualFold(h.Name, matlive.HeaderCommand):
			cmd = h.Value
		}
	}
	id := ""
	if p.Login != nil {
		id = p.Login.MAC
	}
	if keyText != "" && target != "" &&
		(p.Kind == matproto.KindSessionNew || strings.EqualFold(cmd, string(matlive.CommandLive))) {
		if key, ok := parseLiveKey(keyText); ok {
			if _, _, err := matlive.ParseLiveTarget(target); err == nil {
				if id == "" {
					l.mu.Lock()
					id = l.byKey[key.Hex()]
					l.mu.Unlock()
				}
				if id != "" {
					hold := min(time.Duration(resp.LiveSeconds)*time.Second, MaxLiveHold)
					l.arm(id, key, l.now().Add(max(l.o.TTL, hold)))
				}
			}
		}
	}
	l.applyControls(resp.Controls, id)
}

// applyControls hands bounded calibration control packets from an authenticated TLS reply to the
// live hub. The reply is already checked to be a successful TLS answer; the hub only sends once
// the mat is armed and its UDP address is known.
func (l *Live) applyControls(controls []matapi.Control, fallback string) {
	if len(controls) > 4 {
		controls = controls[:4]
	}
	for _, ctrl := range controls {
		if ctrl.Op != matapi.ControlOpSetCalibration {
			continue
		}
		id := fallback
		if ctrl.Mat != "" {
			if mac, ok := matproto.NormalizeMAC(ctrl.Mat); ok {
				id = mac
			}
		}
		if id == "" {
			continue
		}
		l.hub.SetCalibration(id, matlive.Control{
			Op: matlive.OpSetCalibration, DPEnterMin: ctrl.Entry, PForestEnter: ctrl.Score,
			ExitTicks: ctrl.ExitTicks, CalEnabled: ctrl.Enabled,
			PartnerRatio: ctrl.PartnerRatio, PartnerWeight: ctrl.PartnerWeight,
		})
	}
}

func parseLiveKey(s string) (matlive.Key, bool) {
	if len(s) != 32 {
		return matlive.Key{}, false
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return matlive.Key{}, false
	}
	var k matlive.Key
	copy(k[:], b)
	if k.IsZero() {
		return matlive.Key{}, false
	}
	return k, true
}

func matReplyOK(body []byte) bool {
	var env struct {
		Status *int `json:"status"`
	}
	if json.Unmarshal(body, &env) != nil || env.Status == nil {
		return false
	}
	return *env.Status == 0
}

func (l *Live) handleDatagram(d gateway.Datagram) {
	l.hub.Datagram(d.From, d.Data)
}

func (l *Live) onFrame(u livehub.Update) {
	f := matapi.LiveFrame{Mat: u.ID, Frame: u.Frame, Missing: u.Missing, Rebooted: u.Rebooted, At: l.now().UnixMilli()}
	select {
	case l.queue <- f:
	default:
		l.dropped.Add(1)
	}
}

func (l *Live) work(ctx context.Context) {
	defer l.workers.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case f := <-l.queue:
			l.forward(ctx, f)
		}
	}
}

func (l *Live) forward(ctx context.Context, f matapi.LiveFrame) {
	cctx, cancel := context.WithTimeout(ctx, liveCallTimeout)
	defer cancel()
	if err := l.client.SendLiveFrame(cctx, f); err != nil {
		l.failed.Add(1)
		return
	}
	l.forwarded.Add(1)
}
