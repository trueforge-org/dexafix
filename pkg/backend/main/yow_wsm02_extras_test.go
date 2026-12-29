package mainbackend

import (
	"encoding/binary"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/sleepnight"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	p "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matsim "github.com/trueforge-org/dexafix/pkg/withings/wsm02/sim"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

func extrasLogin(t *testing.T, c *matapi.Client) string {
	t.Helper()
	ctx := t.Context()
	call := func(in matapi.Request) []byte {
		t.Helper()
		in.ClientAddr = "192.0.2.1"
		in.Host = matsim.DefaultHost
		out, err := c.Call(ctx, "extras", in)
		if err != nil || out.Status != 200 {
			t.Fatalf("call: %d %v", out.Status, err)
		}
		return out.Body
	}
	onceBody := call(matapi.Request{Route: p.PathOnce, Kind: p.KindOnce})
	var once struct {
		Status int
		Body   struct{ Once string }
	}
	if err := json.Unmarshal(onceBody, &once); err != nil || once.Status != 0 || once.Body.Once == "" {
		t.Fatalf("once: %s %v", onceBody, err)
	}
	var login struct {
		Status int
		Body   struct{ SessionID string }
	}
	fw := int64(129)
	body := call(matapi.Request{Route: p.PathSession, Kind: p.KindSessionNew, Login: &matapi.Login{
		Auth: matMAC, MAC: matMAC, Hash: p.LoginHash(matMAC, matSecret, once.Body.Once), Firmware: &fw,
	}})
	if err := json.Unmarshal(body, &login); err != nil || login.Status != 0 || login.Body.SessionID == "" {
		t.Fatalf("login: %s %v", body, err)
	}
	return login.Body.SessionID
}

func TestWSM02ExtrasPushReportsClipsAndCommandsThroughTheBackend(t *testing.T) {
	b, c, _, id := testMat(t)
	ctx := t.Context()
	ex, ok := b.yow.mats.Service.Registry.(matstore.Extras)
	if !ok {
		t.Fatal("the backend did not receive the SQL extras store")
	}
	// Snoring clips are opted in for this mat.
	if err := b.yow.mats.SetSettings(ctx, id, `{"mm":false}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	sid := extrasLogin(t, c)
	at := time.Now().Add(-time.Minute).Unix()
	call := func(in matapi.Request) matapi.Response {
		t.Helper()
		in.ClientAddr, in.Host, in.SessionID = "192.0.2.1", matsim.DefaultHost, sid
		in.MAC = matMAC
		out, err := c.Call(ctx, "extras", in)
		if err != nil || out.Status != 200 {
			t.Fatalf("call: %d %v", out.Status, err)
		}
		return out
	}

	// A /v2/event push is stored as a sleep-state transition, and a queued command rides on its
	// TLS reply.
	if err := ex.PutCommand(ctx, id, matstore.QueuedCommand{Kind: matlive.CommandBLE, QueuedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	ev := call(matapi.Request{
		Route: p.PathEvent, Kind: p.KindEvent, TLS: true,
		Fields: []matapi.Field{{Key: "type", Value: "76"}, {Key: "epoch", Value: strconv.FormatInt(at, 10)}},
	})
	found := false
	for _, h := range ev.Headers {
		if h.Name == matlive.HeaderCommand && h.Value == string(matlive.CommandBLE) {
			found = true
		}
	}
	if !found {
		t.Fatalf("a queued command was not delivered on the TLS event reply: %+v", ev.Headers)
	}
	st, ok, err := ex.SleepState(ctx, id)
	if err != nil || !ok || st.State != sleepnight.StateAsleep {
		t.Fatalf("sleep push not stored: %+v %v %v", st, ok, err)
	}

	// A signed YRKS key-change report on a binary type 9 upload rotates the stored key.
	newKey, err := matextras.ParseBluetoothKey("101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	ts := uint32(time.Now().Unix())
	if err := ex.SaveKeyState(ctx, id, matstore.KeyState{Pending: &matstore.KeyPending{
		NewKey: newKey, Stamps: matextras.Stamps{Last: ts, Sent: []uint32{ts}},
		StartedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour),
	}}); err != nil {
		t.Fatal(err)
	}
	admin, err := matlive.AdminKey(matMAC, matSecret)
	if err != nil {
		t.Fatal(err)
	}
	body := append([]byte("YRKS"), 1, byte(matextras.KeyApplied), 0, 0)
	body = binary.LittleEndian.AppendUint32(body, ts)
	body = binary.LittleEndian.AppendUint64(body, matlive.Tag(admin, body))
	rep := call(matapi.Request{Route: p.PathMaint, Kind: p.KindOther, Source: 1, Type: 9, Binary: body, TLS: true})
	if string(rep.Body) != string(p.OKReply()) {
		t.Fatalf("report reply: %s", rep.Body)
	}
	if k, ok, err := ex.KeyState(ctx, id); err != nil || !ok || k.Pending != nil || k.Current != newKey {
		t.Fatalf("key report not applied: %+v %v %v", k, ok, err)
	}

	// A valid YSNC clip records its metadata and stores its audio in the body service.
	clip := make([]byte, 16+4+600)
	copy(clip, "YSNC")
	clip[4] = 1
	clip[5] = 1
	binary.LittleEndian.PutUint16(clip[8:], 4076)
	binary.LittleEndian.PutUint16(clip[10:], 1200)
	binary.LittleEndian.PutUint32(clip[12:], uint32(time.Now().Add(-time.Hour).Unix()))
	call(matapi.Request{Route: p.PathMaint, Kind: p.KindOther, Source: 1, Type: 9, Binary: clip, TLS: true})
	clips, err := ex.Clips(ctx, id)
	if err != nil || len(clips) != 1 || clips[0].DeviceID != id || clips[0].SampleRate != 4076 {
		t.Fatalf("clip metadata not stored: %+v %v", clips, err)
	}
}
