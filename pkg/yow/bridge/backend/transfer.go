package bridgebackend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// The firmware store's side of the set-up flow (design section 24.7). A firmware.generate of a
// person's panel is answered by sending the bridge the stored patched image, or goes to the bridge
// and the image it made is read back and kept before the panel hears of it. The commands of such a
// transfer are the server's own: their ids and reply address start with serverPrefix, so that no
// reply of theirs reaches a panel or the relay. A bridge does one thing at a time, so there is one
// command in flight, and it takes one place of the bridge's queue.
//
// Nothing a panel sends chooses what is sent or read: the image sent is the one the server holds for
// the model, and only bytes with the pinned size and hash are kept.

const (
	serverPrefix = "srv-"
	// chunkBytes is the most of an image in one command or reply.
	chunkBytes = 32 << 10
	// busyRetries is how often a command is asked again of a bridge that still ends the last one.
	busyRetries = 5
	busyMarker  = "DEVICE_BUSY"

	stageSending = "Sending the stored image to the bridge"
	stageSaving  = "Saving a copy"
)

// ErrTransferring refuses a command while the server moves a firmware image to or from the bridge.
var ErrTransferring = errors.New("The server is moving a firmware image; wait until it is done")

// FirmwarePlan is what the firmware store wants for a firmware.generate.
type FirmwarePlan struct {
	Pin   yowprofile.Image // the patched image pinned for the model
	Image []byte           // that image when it is stored, else nil
}

// Firmware is the firmware store as the broker uses it. model is YOW's key of a model.
type Firmware interface {
	// Plan is asked at every firmware.generate; false leaves it to the bridge (the store is off, or
	// there is no pin for the model).
	Plan(ctx context.Context, model string) (FirmwarePlan, bool)
	// Save keeps an image read from a bridge. Its size and hash are the pinned ones.
	Save(ctx context.Context, actor Actor, model string, image []byte) error
	// Sent records that a stored image went to a bridge.
	Sent(ctx context.Context, actor Actor, model string, pin yowprofile.Image)
}

// saveWanted is kept with a forwarded firmware.generate whose image is not stored yet.
type saveWanted struct {
	actor Actor
	model string
	pin   yowprofile.Image
}

// transfer is the one image that moves to or from the bridge of a line.
type transfer struct {
	h       *helperConn
	ctx     context.Context
	cancel  context.CancelFunc
	command bridgeproto.Command // the firmware.generate of the panel
	// canceled: the person asked to stop. waiting and replies: the server's command in flight.
	canceled bool
	waiting  string
	replies  chan bridgeproto.Event
}

// startTransfer makes the transfer of a line and runs it. The caller holds mu, the line has none and
// the broker is not closed.
func (b *Broker) startTransfer(h *helperConn, c bridgeproto.Command, run func(*transfer)) {
	ctx, cancel := context.WithTimeout(h.ctx, b.t.Transfer)
	t := &transfer{h: h, ctx: ctx, cancel: cancel, command: c, replies: make(chan bridgeproto.Event, 1)}
	h.line.transfer = t
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		defer cancel()
		run(t)
	}()
}

// endTransfer frees the line and tells the panels what the bridge has now.
func (b *Broker) endTransfer(t *transfer) {
	l := t.h.line
	b.mu.Lock()
	current := l.transfer == t
	if current {
		l.transfer = nil
	}
	b.mu.Unlock()
	if current && b.ctx.Err() == nil {
		b.announce(l, b.listening(l))
	}
}

// duringTransfer takes a command that comes while an image moves: handled is false for those that
// still go to the bridge. The caller holds mu.
func (b *Broker) duringTransfer(l *line, c bridgeproto.Command, target string) (handled, stopped bool, err error) {
	t := l.transfer
	switch {
	case c.ID == t.command.ID && c.Fingerprint() == t.command.Fingerprint():
		return true, false, nil // the same command again
	case c.Name == bridgeproto.CmdDescribe:
		return false, false, nil
	case c.Name == bridgeproto.CmdOperationCancel:
		if target != t.command.OperationID {
			return false, false, nil
		}
		t.canceled = true
		t.cancel()
		return true, true, nil
	}
	return true, false, ErrTransferring
}

// reply takes a message of the bridge about a command of the server: only the end of the one that
// is waited for counts.
func (b *Broker) reply(l *line, e bridgeproto.Event) {
	if !e.Final() {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if t := l.transfer; t != nil && t.waiting == e.ID {
		t.waiting = ""
		t.replies <- e // room for one, and only one is waited for
	}
}

// ask sends a command of the server and returns the result of it.
func (b *Broker) ask(t *transfer, name string, params map[string]any) (bridgeproto.Event, error) {
	var none bridgeproto.Event
	for attempt := 1; ; attempt++ {
		if err := t.ctx.Err(); err != nil {
			return none, err
		}
		id := serverPrefix + randomHex(16)
		c := bridgeproto.Command{ID: id, OperationID: id, Name: name, Parameters: marshal(params), ReplyTo: id}
		b.mu.Lock()
		t.waiting = id
		b.mu.Unlock()
		if err := t.h.write(c.Encode()); err != nil {
			return none, err
		}
		var e bridgeproto.Event
		select {
		case <-t.ctx.Done():
			return none, t.ctx.Err()
		case e = <-t.replies:
		}
		if e.Kind == bridgeproto.KindResult {
			return e, nil
		}
		out, _ := e.Browser()
		var failure struct{ Code, Message string }
		_ = json.Unmarshal(out.Error, &failure) // without one, the reason stays empty
		if attempt >= busyRetries || !strings.Contains(failure.Code+" "+failure.Message, busyMarker) {
			return none, fmt.Errorf("the bridge refused %s: %s", name, failure.Message)
		}
		select {
		case <-t.ctx.Done():
			return none, t.ctx.Err()
		case <-time.After(b.t.Busy):
		}
	}
}

// progress tells the panel how far the transfer of its command is.
func (b *Broker) progress(t *transfer, kind, stage string, done, total int) {
	c := t.command
	p := map[string]any{"operationId": c.OperationID, "name": c.Name, "state": "running", "stage": stage}
	if total > 0 {
		p["bytesDone"], p["bytesTotal"] = done, total
	}
	b.toPanel(t, bridgeproto.BrowserEvent{Kind: kind, Progress: marshal(p)})
}

// toPanel gives the panel of the command an event of the server about it.
func (b *Broker) toPanel(t *transfer, e bridgeproto.BrowserEvent) {
	c := t.command
	e.Protocol, e.Version = bridgeproto.Protocol, bridgeproto.Version
	e.ID, e.OperationID, e.Name = c.ID, c.OperationID, c.Name
	b.send(t.h.line, c.ReplyTo, marshal(e))
}

func (b *Broker) toPanelError(t *transfer, code, message string, retryable bool) {
	b.toPanel(t, bridgeproto.BrowserEvent{Kind: bridgeproto.KindError,
		Error: marshal(map[string]any{"code": code, "message": message, "retryable": retryable})})
}

// sendImage gives the bridge the stored image and answers the panel as firmware.generate would. When
// the bridge does not take it, the command goes to the bridge as it came.
func (b *Broker) sendImage(t *transfer, actor Actor, model string, plan FirmwarePlan) {
	b.progress(t, bridgeproto.KindAccepted, stageSending, 0, len(plan.Image))
	artifact, err := b.upload(t, model, plan)
	b.mu.Lock()
	canceled := t.canceled
	b.mu.Unlock()
	switch {
	case b.ctx.Err() != nil: // the server stops
	case canceled:
		b.endTransfer(t)
		b.toPanelError(t, "CANCELLED", "The operation was cancelled.", true)
	case t.h.gone.Load() || t.h.ctx.Err() != nil:
		b.endTransfer(t)
		b.toPanelError(t, "BRIDGE_DISCONNECTED", "The bridge was disconnected while the image was sent; try again.", true)
	case err != nil:
		log.Warn().Err(err).Msg("could not send the stored image; the bridge makes it itself")
		b.handOver(t)
	default:
		b.cfg.Firmware.Sent(b.ctx, actor, model, plan.Pin)
		b.endTransfer(t)
		b.toPanel(t, bridgeproto.BrowserEvent{Kind: bridgeproto.KindResult, Result: artifact})
	}
}

// handOver sends the panel's command to the bridge after all.
func (b *Broker) handOver(t *transfer) {
	l, c := t.h.line, t.command
	b.mu.Lock()
	if l.transfer == t {
		l.transfer = nil
	}
	err := t.h.write(c.Encode())
	if err == nil {
		l.pending[c.ID] = pending{fingerprint: c.Fingerprint(), replyTo: c.ReplyTo, name: c.Name, operation: c.OperationID, at: time.Now(), conn: t.h}
	}
	b.mu.Unlock()
	if err != nil {
		b.toPanelError(t, "refused", err.Error(), true)
	}
}

// upload is artifact.begin, the chunks and artifact.finish; it returns what the panel may see of the
// artifact.
func (b *Broker) upload(t *transfer, model string, plan FirmwarePlan) (json.RawMessage, error) {
	e, err := b.ask(t, bridgeproto.CmdArtifactBegin, map[string]any{"model": model, "size": plan.Pin.Size, "sha256": plan.Pin.SHA256,
		"filename": fmt.Sprintf("%s_yow_%d.bin", strings.ToLower(model), plan.Pin.Version)})
	if err != nil {
		return nil, err
	}
	var begun struct {
		TransferID string `json:"transferId"`
	}
	if json.Unmarshal(e.RawResult(), &begun) != nil || begun.TransferID == "" {
		return nil, errors.New("the bridge began no transfer")
	}
	for offset := 0; offset < len(plan.Image); {
		part := plan.Image[offset:min(offset+chunkBytes, len(plan.Image))]
		e, err := b.ask(t, bridgeproto.CmdArtifactChunk, map[string]any{"transferId": begun.TransferID, "offset": offset,
			"dataBase64": base64.StdEncoding.EncodeToString(part)})
		if err != nil {
			return nil, err
		}
		offset += len(part)
		var got struct {
			NextOffset int `json:"nextOffset"`
		}
		if json.Unmarshal(e.RawResult(), &got) != nil || got.NextOffset != offset {
			return nil, errors.New("the bridge lost its place in the transfer")
		}
		b.progress(t, bridgeproto.KindProgress, stageSending, offset, len(plan.Image))
	}
	e, err = b.ask(t, bridgeproto.CmdArtifactFinish, map[string]any{"transferId": begun.TransferID})
	if err != nil {
		return nil, err
	}
	var done struct {
		ArtifactID string `json:"artifactId"`
		SHA256     string `json:"sha256"`
	}
	if json.Unmarshal(e.RawResult(), &done) != nil || done.ArtifactID == "" || done.SHA256 != plan.Pin.SHA256 {
		return nil, errors.New("the bridge did not take the image")
	}
	out, _ := e.Browser()
	return out.Result, nil
}

// saveImage reads the image the bridge made, keeps it, and only then passes the result of
// firmware.generate on. It is passed on whatever becomes of the copy.
func (b *Broker) saveImage(t *transfer, want saveWanted, artifactID string, out bridgeproto.BrowserEvent, to string) {
	b.progress(t, bridgeproto.KindProgress, stageSaving, 0, 0)
	image, err := b.download(t, artifactID, want.pin)
	if err == nil {
		err = b.cfg.Firmware.Save(b.ctx, want.actor, want.model, image)
	}
	if b.ctx.Err() != nil {
		return
	}
	if err != nil {
		log.Warn().Err(err).Msg("could not keep a copy of the firmware image")
	}
	b.endTransfer(t)
	b.send(t.h.line, to, marshal(out))
}

// download reads an artifact of the bridge, which must be exactly the pinned image.
func (b *Broker) download(t *transfer, artifactID string, pin yowprofile.Image) ([]byte, error) {
	wrong := errors.New("the bridge gave another image than the pinned one")
	var image bytes.Buffer
	// A read gives at most chunkBytes; a bridge that gives less may need more reads, but not many.
	for range 2*(pin.Size/chunkBytes) + 8 {
		e, err := b.ask(t, bridgeproto.CmdArtifactRead, map[string]any{"artifactId": artifactID, "offset": image.Len()})
		if err != nil {
			return nil, err
		}
		var got struct {
			Data       string `json:"dataBase64"`
			NextOffset int    `json:"nextOffset"`
			Done       bool   `json:"done"`
		}
		if json.Unmarshal(e.RawResult(), &got) != nil {
			return nil, wrong
		}
		part, err := base64.StdEncoding.DecodeString(got.Data)
		if err != nil || len(part) == 0 || len(part) > chunkBytes || image.Len()+len(part) > pin.Size {
			return nil, wrong
		}
		image.Write(part)
		if got.NextOffset != image.Len() {
			return nil, wrong
		}
		if got.Done {
			sum := sha256.Sum256(image.Bytes())
			if image.Len() != pin.Size || hex.EncodeToString(sum[:]) != pin.SHA256 {
				return nil, wrong
			}
			return image.Bytes(), nil
		}
	}
	return nil, errors.New("the bridge did not finish the image")
}

// withoutServerOperation takes a command of the server out of a snapshot: panels know nothing of
// them.
func withoutServerOperation(snap json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	var op struct{ OperationID string }
	if json.Unmarshal(snap, &m) != nil || json.Unmarshal(m["activeOperation"], &op) != nil || !strings.HasPrefix(op.OperationID, serverPrefix) {
		return snap
	}
	delete(m, "activeOperation")
	return marshal(m)
}
