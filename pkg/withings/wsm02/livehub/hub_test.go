package livehub

import (
	"encoding/binary"
	"errors"
	"math/bits"
	"net/netip"
	"sync"
	"testing"
	"time"

	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

var (
	keyA  = matlive.Key{1}
	keyB  = matlive.Key{2}
	addrA = netip.MustParseAddrPort("192.0.2.10:8446")
	addrB = netip.MustParseAddrPort("192.0.2.11:50000")
)

// sipTag is SipHash-2-4, written apart from the package under test, to make frames.
func sipTag(key matlive.Key, data []byte) uint64 {
	k0, k1 := binary.LittleEndian.Uint64(key[:8]), binary.LittleEndian.Uint64(key[8:])
	v0, v1, v2, v3 := k0^0x736f6d6570736575, k1^0x646f72616e646f6d, k0^0x6c7967656e657261, k1^0x7465646279746573
	round := func() {
		v0 += v1
		v1 = bits.RotateLeft64(v1, 13) ^ v0
		v0 = bits.RotateLeft64(v0, 32)
		v2 += v3
		v3 = bits.RotateLeft64(v3, 16) ^ v2
		v0 += v3
		v3 = bits.RotateLeft64(v3, 21) ^ v0
		v2 += v1
		v1 = bits.RotateLeft64(v1, 17) ^ v2
		v2 = bits.RotateLeft64(v2, 32)
	}
	block := func(m uint64) {
		v3 ^= m
		round()
		round()
		v0 ^= m
	}
	n := len(data)
	for ; len(data) >= 8; data = data[8:] {
		block(binary.LittleEndian.Uint64(data))
	}
	var last [8]byte
	copy(last[:], data)
	last[7] = byte(n)
	block(binary.LittleEndian.Uint64(last[:]))
	v2 ^= 0xff
	for range 4 {
		round()
	}
	return v0 ^ v1 ^ v2 ^ v3
}

func frame(key matlive.Key, seq, uptime uint32) []byte {
	p := make([]byte, matlive.FrameSize)
	copy(p, matlive.TelemetryMagic)
	p[4] = 1
	binary.LittleEndian.PutUint32(p[8:], seq)
	binary.LittleEndian.PutUint32(p[12:], uptime)
	binary.LittleEndian.PutUint64(p[56:], sipTag(key, p[:56]))
	return p
}

type sent struct {
	to netip.AddrPort
	c  matlive.Control
}

type rig struct {
	t       *testing.T
	h       *Hub
	now     time.Time
	sent    []sent
	updates []Update
}

func newRig(t *testing.T, o Options) *rig {
	r := &rig{t: t, now: time.Unix(1800000000, 0)}
	o.Now = func() time.Time { return r.now }
	o.OnFrame = func(u Update) { r.updates = append(r.updates, u) }
	o.Send = func(to netip.AddrPort, p []byte) error {
		for _, key := range []matlive.Key{keyA, keyB} {
			if c, err := matlive.DecodeControl(p, key); err == nil {
				r.sent = append(r.sent, sent{to, c})
				return nil
			}
		}
		t.Errorf("a control packet under no known key: %x", p)
		return errors.New("unreadable")
	}
	r.h = New(o)
	return r
}

func (r *rig) arm(id string, key matlive.Key, d time.Duration) {
	r.t.Helper()
	if err := r.h.Arm(id, key, r.now.Add(d)); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) take() []sent {
	s := r.sent
	r.sent = nil
	return s
}

func TestTheFirstFrameOfAnArmedMatIsHandedOnAndKeptGoing(t *testing.T) {
	r := newRig(t, Options{})
	r.arm("a", keyA, time.Hour)
	r.h.Datagram(addrA, frame(keyA, 1, 1000))
	if len(r.updates) != 1 || r.updates[0].ID != "a" || r.updates[0].Frame.TxSeq != 1 {
		t.Fatalf("updates %+v", r.updates)
	}
	got := r.take()
	if len(got) != 1 || got[0].to != addrA || got[0].c.Op != matlive.OpStart || got[0].c.FPS != 5 ||
		got[0].c.Lifetime != 12 || !got[0].c.Restart {
		t.Fatalf("sent %+v", got)
	}

	r.now = r.now.Add(time.Second)
	r.h.Datagram(addrA, frame(keyA, 4, 2000))
	if len(r.take()) != 0 {
		t.Fatal("a START before the interval")
	}
	if len(r.updates) != 2 || r.updates[1].Missing != 2 {
		t.Fatalf("updates %+v", r.updates)
	}

	r.now = r.now.Add(3 * time.Second)
	r.h.Datagram(addrA, frame(keyA, 5, 5000))
	next := r.take()
	if len(next) != 1 || next[0].c.Restart || next[0].c.Seq <= got[0].c.Seq {
		t.Fatalf("keep-alive %+v after %+v", next, got)
	}
}

func TestARepeatedOrLateFrameIsDroppedAndARebootIsSaid(t *testing.T) {
	r := newRig(t, Options{})
	r.arm("a", keyA, time.Hour)
	r.h.Datagram(addrA, frame(keyA, 10, 60000))
	r.h.Datagram(addrA, frame(keyA, 10, 60000))
	r.h.Datagram(addrB, frame(keyA, 9, 59000))
	if len(r.updates) != 1 {
		t.Fatalf("updates %+v", r.updates)
	}
	if got := r.take(); len(got) != 1 || got[0].to != addrA {
		t.Fatalf("a replay moved the address: %+v", got)
	}
	r.now = r.now.Add(10 * time.Second)
	r.h.Datagram(addrA, frame(keyA, 1, 3000))
	if len(r.updates) != 2 || !r.updates[1].Rebooted {
		t.Fatalf("updates %+v", r.updates)
	}
}

func TestWhatIsNotAFrameOfAnArmedMatIsIgnored(t *testing.T) {
	r := newRig(t, Options{})
	r.h.Datagram(addrA, frame(keyA, 1, 1000)) // nothing armed
	r.arm("a", keyA, time.Minute)
	wrongMagic := frame(keyA, 1, 1000)
	wrongMagic[0] = 'X'
	for _, p := range [][]byte{nil, frame(keyA, 1, 1000)[:63], append(frame(keyA, 1, 1000), 0), wrongMagic, frame(keyB, 1, 1000)} {
		r.h.Datagram(addrA, p)
	}
	r.now = r.now.Add(time.Minute)
	r.h.Datagram(addrA, frame(keyA, 2, 2000)) // expired
	r.h.Tick()
	if len(r.updates) != 0 || len(r.take()) != 0 || r.h.Armed() != 0 {
		t.Fatalf("updates %+v", r.updates)
	}
}

func TestEachFrameGoesToTheMatWhoseKeyTaggedIt(t *testing.T) {
	r := newRig(t, Options{})
	r.arm("a", keyA, time.Hour)
	r.arm("b", keyB, time.Hour)
	// Both behind one address, taking turns: the hint is wrong every other time.
	for i := uint32(1); i <= 3; i++ {
		r.h.Datagram(addrA, frame(keyA, i, 1000*i))
		r.h.Datagram(addrA, frame(keyB, i, 1000*i))
	}
	r.h.Datagram(addrA, frame(keyB, 4, 4000)) // the hint is right
	var ids string
	for _, u := range r.updates {
		ids += u.ID
	}
	if ids != "abababb" || r.h.Armed() != 2 {
		t.Fatalf("ids %q", ids)
	}
}

func TestAMatThatMovesIsAnsweredAtItsNewAddressOnItsListeningPort(t *testing.T) {
	r := newRig(t, Options{})
	r.arm("a", keyA, time.Hour)
	r.h.Datagram(addrA, frame(keyA, 1, 1000))
	r.take()
	r.now = r.now.Add(5 * time.Second)
	r.h.Datagram(addrB, frame(keyA, 2, 6000))
	got := r.take()
	if len(got) != 1 || got[0].to != netip.AddrPortFrom(addrB.Addr(), matlive.DefaultUDPPort) {
		t.Fatalf("sent %+v", got)
	}
}

func TestTickKeepsAQuietStreamGoingUntilTheArmingEnds(t *testing.T) {
	r := newRig(t, Options{Interval: 2 * time.Second, FPS: 200, Lifetime: 200, MatPort: 9})
	r.arm("a", keyA, 10*time.Second)
	r.arm("b", keyB, time.Hour) // never heard: no address to send to
	r.h.Tick()
	r.h.Datagram(addrA, frame(keyA, 1, 1000))
	first := r.take()
	if len(first) != 1 || first[0].c.FPS != matlive.MaxFPS || first[0].c.Lifetime != matlive.MaxLifetime || first[0].to.Port() != 9 {
		t.Fatalf("sent %+v", first)
	}
	r.h.Tick()
	if len(r.take()) != 0 {
		t.Fatal("too soon")
	}
	r.now = r.now.Add(2 * time.Second)
	r.h.Tick()
	if got := r.take(); len(got) != 1 || got[0].c.Op != matlive.OpStart {
		t.Fatalf("sent %+v", got)
	}
	r.now = r.now.Add(time.Minute)
	r.h.Tick()
	if len(r.take()) != 0 {
		t.Fatal("a START after the arming ended")
	}
}

func TestDisarmStopsTheStreamAndArmingAgainKeepsTheReplayState(t *testing.T) {
	r := newRig(t, Options{})
	r.h.Disarm("nobody")
	r.arm("quiet", keyB, time.Hour)
	r.h.Disarm("quiet")
	if len(r.take()) != 0 {
		t.Fatal("a STOP to a mat with no address")
	}
	r.arm("a", keyA, time.Hour)
	r.h.Datagram(addrA, frame(keyA, 5, 60000))
	r.take()
	r.h.Disarm("a")
	if got := r.take(); len(got) != 1 || got[0].c.Op != matlive.OpStop || got[0].c.Restart {
		t.Fatalf("sent %+v", got)
	}
	r.h.Disarm("a")
	r.h.Datagram(addrA, frame(keyA, 6, 60100))
	if len(r.take()) != 0 || len(r.updates) != 1 {
		t.Fatal("a disarmed mat is still listened to")
	}
	r.arm("a", keyA, time.Hour)
	if got := r.take(); len(got) != 1 || got[0].c.Op != matlive.OpStart || !got[0].c.Restart {
		t.Fatalf("arming a known mat sent %+v", got)
	}
	r.h.Datagram(addrA, frame(keyA, 5, 60000))
	if len(r.updates) != 1 {
		t.Fatal("an old frame passed after arming again")
	}
}

func TestANewKeyStartsTheMatAfresh(t *testing.T) {
	r := newRig(t, Options{})
	r.arm("a", keyA, time.Hour)
	r.h.Datagram(addrA, frame(keyA, 5, 60000))
	r.take()
	r.arm("a", keyB, time.Hour)
	if len(r.take()) != 0 {
		t.Fatal("sent to the old address under the new key")
	}
	r.h.Datagram(addrA, frame(keyA, 6, 60100))
	r.h.Datagram(addrA, frame(keyB, 1, 1000))
	if len(r.updates) != 2 || r.updates[1].Frame.TxSeq != 1 {
		t.Fatalf("updates %+v", r.updates)
	}
}

func TestTheNumberOfMatsIsBounded(t *testing.T) {
	r := newRig(t, Options{MaxMats: 2})
	r.arm("a", keyA, time.Minute)
	r.h.Datagram(addrA, frame(keyA, 1, 1000))
	r.arm("b", keyB, 2*time.Minute)
	if err := r.h.Arm("c", keyA, r.now.Add(time.Hour)); !errors.Is(err, ErrFull) {
		t.Fatalf("got %v", err)
	}
	r.now = r.now.Add(3 * time.Minute)
	r.arm("c", keyA, time.Hour) // takes the place of a, which ended longest ago
	if _, ok := r.h.mats["a"]; ok || len(r.h.mats) != 2 || len(r.h.byFrom) != 0 {
		t.Fatalf("mats %v, addresses %v", r.h.mats, r.h.byFrom)
	}
}

func TestArmRefusesWhatCannotBeArmed(t *testing.T) {
	r := newRig(t, Options{})
	for want, err := range map[error]error{
		ErrNoID:    r.h.Arm("", keyA, r.now.Add(time.Hour)),
		ErrNoKey:   r.h.Arm("a", matlive.Key{}, r.now.Add(time.Hour)),
		ErrExpired: r.h.Arm("a", keyA, r.now),
	} {
		if !errors.Is(err, want) {
			t.Errorf("got %v, want %v", err, want)
		}
	}
}

func TestAHubWorksWithItsDefaultClockAndNoFrameCallbackFromManyGoroutines(t *testing.T) {
	h := New(Options{Send: func(netip.AddrPort, []byte) error { return nil }})
	if err := h.Arm("a", keyA, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.Datagram(addrA, frame(keyA, uint32(i+1), 1000))
			h.Tick()
		}()
	}
	wg.Wait()
	if h.Armed() != 1 {
		t.Fatal("not armed")
	}
}
