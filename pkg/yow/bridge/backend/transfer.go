package bridgebackend

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// The firmware store's side of the set-up flow (design section 24.7). The bridge makes no image: a
// firmware.generate of a person's panel is answered by sending the bridge the stored patched image.
// The commands of such a transfer are the server's own: their ids and reply address start with
// serverPrefix, so that no reply of theirs reaches a panel or the relay. A bridge does one thing at
// a time, so there is one command in flight, and it takes one place of the bridge's queue.
//
// A panel names the model and, optionally, the recipe reference; the image sent is the one the
// server holds for that recipe, or the model's default when none is named.
//
// The server waits, within a bound, for the workers to make what is missing and sends the stored
// image, or says what is missing.

const (
	serverPrefix = "srv-"
	// chunkBytes is the most of an image in one command or reply.
	chunkBytes = 32 << 10
	// busyRetries is how often a command is asked again of a bridge that still ends the last one.
	busyRetries = 5
	busyMarker  = "DEVICE_BUSY"

	stageSending = "Sending the stored image to the bridge"
	stageStock   = "Waiting for the server to download the stock firmware"
	stagePatch   = "Waiting for the server to patch the firmware"
)

// ErrTransferring refuses a command while the server moves a firmware image to the bridge.
var ErrTransferring = errors.New("The server is moving a firmware image; wait until it is done")

// Why the server has no image for a bridge; the panel shows their texts.
var (
	ErrNoFirmware = errors.New("The server has no firmware for this model.")

	errNoStock = errors.New("The server does not have the stock firmware for this model yet. Try again later, " +
		"or ask your administrator to check the firmware downloads.")
	errNoPatch = errors.New("The server does not have the patched firmware for this model yet. Try again later, " +
		"or ask your administrator to check the firmware patching.")
	errStoreRead = errors.New("The server could not read its firmware store; try again.")
)

// FirmwareState is how far the server is with the patched image of a model.
type FirmwareState struct {
	Stored  bool // the patched image is in the store
	Stock   bool // the stock image is
	Working bool // a download of the stock image or a patch of it is queued or runs
}

// FirmwarePlan is what the firmware store wants for a firmware.generate.
type FirmwarePlan struct {
	Pin    yowprofile.Image // the patched image pinned for the model
	Stored bool             // that image is in the store
}

// Firmware is the firmware store as the broker uses it. model is YOW's key of a model; ref names
// the recipe within it ("<stock version>/<id>"), empty for the model's default.
type Firmware interface {
	// Want asks the workers for what is missing of the patched image of a recipe: ErrNoFirmware when
	// there is no such model or recipe.
	Want(ctx context.Context, actor Actor, model, ref string) (FirmwarePlan, error)
	// State tells how far that is.
	State(ctx context.Context, model, ref string) (FirmwareState, error)
	// Load reads the stored image that Want told of.
	Load(ctx context.Context, model, ref string) ([]byte, error)
	// Sent records that a stored image went to a bridge.
	Sent(ctx context.Context, actor Actor, model, ref string, pin yowprofile.Image)
}

// transfer is the one image that moves to the bridge of a line.
type transfer struct {
	h       *helperConn
	ctx     context.Context
	cancel  context.CancelFunc
	command bridgeproto.Command // the firmware.generate of the panel
	// canceled: the person asked to stop. waiting and replies: the server's command in flight.
	canceled bool
	waiting  string
	replies  chan bridgeproto.Event
	// preparing: nothing moves yet, the server waits for the image.
	preparing bool
	// stage, done and total are how far it is, for a panel that opens meanwhile.
	stage       string
	done, total int
}

// startTransfer makes the transfer of a line and runs it within timeout. The caller holds mu, the
// line has none and the broker is not closed.
func (b *Broker) startTransfer(h *helperConn, c bridgeproto.Command, timeout time.Duration, run func(*transfer)) {
	ctx, cancel := context.WithTimeout(h.ctx, timeout)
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
	case (c.Name == bridgeproto.CmdDisconnect || c.Name == bridgeproto.CmdSleepDisconnect) && t.preparing:
		// The scale or mat may be let go of while the server waits: that ends the wait too.
		t.canceled = true
		t.cancel()
		return false, false, nil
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
	if f := l.sleepFlow; f != nil && f.waiting == e.ID {
		f.waiting = ""
		select {
		case f.replies <- e:
		default:
		}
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

// progress tells the panels how far the transfer is.
func (b *Broker) progress(t *transfer, kind, stage string, done, total int) {
	b.mu.Lock()
	t.stage, t.done, t.total = stage, done, total
	p := t.state()
	b.mu.Unlock()
	b.toPanel(t, bridgeproto.BrowserEvent{Kind: kind, Progress: p})
}

// state is the operation of the transfer, as a panel sees one. The caller holds mu.
func (t *transfer) state() json.RawMessage {
	c := t.command
	p := map[string]any{"operationId": c.OperationID, "name": c.Name, "state": "running", "stage": t.stage}
	if t.total > 0 {
		p["bytesDone"], p["bytesTotal"] = t.done, t.total
	}
	return marshal(p)
}

// withTransfer puts the transfer in a snapshot as its active operation, so that a panel that opens
// meanwhile can follow and stop it. The caller holds mu.
func withTransfer(snap json.RawMessage, t *transfer) json.RawMessage {
	var m map[string]json.RawMessage
	_ = json.Unmarshal(snap, &m) // the bridge may not have told of itself yet
	if m == nil {
		m = map[string]json.RawMessage{}
	}
	m["activeOperation"] = t.state()
	return marshal(m)
}

// toPanel gives the panels of the holder an event of the server about the command: the one that sent
// it may have been reloaded since.
func (b *Broker) toPanel(t *transfer, e bridgeproto.BrowserEvent) {
	c := t.command
	e.Protocol, e.Version = bridgeproto.Protocol, bridgeproto.Version
	e.ID, e.OperationID, e.Name = c.ID, c.OperationID, c.Name
	b.toHolder(t.h.line, marshal(e))
}

func (b *Broker) toPanelError(t *transfer, code, message string, retryable bool) {
	b.toPanel(t, bridgeproto.BrowserEvent{Kind: bridgeproto.KindError,
		Error: marshal(map[string]any{"code": code, "message": message, "retryable": retryable})})
}

func (b *Broker) cancelled(t *transfer) {
	b.toPanelError(t, "CANCELLED", "The operation was cancelled.", true)
}

func (b *Broker) disconnected(t *transfer) {
	b.toPanelError(t, "BRIDGE_DISCONNECTED", "The bridge was disconnected while the image was sent; try again.", true)
}

// startImage answers the firmware.generate of a panel. The caller holds mu, as for startTransfer.
func (b *Broker) startImage(h *helperConn, actor Actor, c bridgeproto.Command, model, ref string) {
	b.startTransfer(h, c, b.t.Prepare+b.t.Transfer, func(t *transfer) { b.serveImage(t, actor, model, ref) })
	h.line.transfer.preparing = true
}

// serveImage waits for the stored image of a recipe and gives it to the bridge. Whatever goes wrong,
// the command is never forwarded: the bridge makes no image.
func (b *Broker) serveImage(t *transfer, actor Actor, model, ref string) {
	pin, err := b.awaitImage(t, actor, model, ref)
	var artifact json.RawMessage
	sending := false
	b.mu.Lock()
	t.preparing = false
	b.mu.Unlock()
	if err == nil { // a cancel or a disconnect that just came has ended ctx: nothing is sent then
		sending = true
		ctx, cancel := context.WithTimeout(t.ctx, b.t.Transfer)
		defer cancel()
		t.ctx = ctx
		var image []byte
		b.progress(t, bridgeproto.KindProgress, stageSending, 0, pin.Size)
		if image, err = b.cfg.Firmware.Load(t.ctx, model, ref); err == nil {
			artifact, err = b.upload(t, model, ref, pin, image)
		}
	}
	b.mu.Lock()
	canceled := t.canceled
	b.mu.Unlock()
	if b.ctx.Err() != nil { // the server stops
		return
	}
	b.endTransfer(t)
	switch {
	case canceled:
		b.cancelled(t)
	case t.h.gone.Load() || t.h.ctx.Err() != nil:
		if sending {
			b.disconnected(t)
		} else {
			b.toPanelError(t, "BRIDGE_DISCONNECTED", "The bridge was disconnected while the server prepared the image; try again.", true)
		}
	case sending && err != nil:
		log.Warn().Err(err).Msg("could not send the stored image to the bridge")
		b.toPanelError(t, "FIRMWARE_SEND_FAILED", "The server could not send the image to the bridge; try again.", true)
	case errors.Is(err, ErrNoFirmware):
		b.toPanelError(t, "FIRMWARE_UNAVAILABLE", err.Error(), false)
	case err != nil:
		b.toPanelError(t, "FIRMWARE_NOT_READY", err.Error(), true)
	default:
		b.cfg.Firmware.Sent(b.ctx, actor, model, ref, pin)
		b.toPanel(t, bridgeproto.BrowserEvent{Kind: bridgeproto.KindResult, Result: artifact})
	}
}

// awaitImage asks for the patched image of a recipe and waits until it is stored, telling the panel
// what it waits for. It gives up at once when nothing is being made.
func (b *Broker) awaitImage(t *transfer, actor Actor, model, ref string) (yowprofile.Image, error) {
	var none yowprofile.Image
	ctx, cancel := context.WithTimeout(t.ctx, b.t.Prepare)
	defer cancel()
	plan, err := b.cfg.Firmware.Want(ctx, actor, model, ref)
	missing, kind := errStoreRead, bridgeproto.KindAccepted
	for err == nil {
		var st FirmwareState
		if st, err = b.cfg.Firmware.State(ctx, model, ref); err != nil {
			break
		}
		if st.Stored {
			return plan.Pin, nil
		}
		stage := stageStock
		missing = errNoStock
		if st.Stock {
			stage, missing = stagePatch, errNoPatch
		}
		if !st.Working {
			return none, missing
		}
		b.progress(t, kind, stage, 0, 0)
		kind = bridgeproto.KindProgress
		select {
		case <-ctx.Done():
			return none, missing
		case <-time.After(b.t.Poll):
		}
	}
	switch {
	case errors.Is(err, ErrNoFirmware):
		return none, err
	case ctx.Err() != nil:
		return none, missing
	}
	log.Error().Err(err).Msg("could not read the firmware store for the bridge")
	return none, errStoreRead
}

// upload is artifact.begin (a mat's image has a command of its own), the chunks and artifact.finish;
// it returns what the panel may see of the artifact.
func (b *Broker) upload(t *transfer, model, ref string, pin yowprofile.Image, image []byte) (json.RawMessage, error) {
	filename := fmt.Sprintf("%s_yow_%d.bin", strings.ToLower(model), pin.Version)
	if ref != "" { // another recipe includes its reference, the default keeps its name
		filename = fmt.Sprintf("%s_%s_yow_%d.bin", strings.ToLower(model), strings.ReplaceAll(ref, "/", "-"), pin.Version)
	}
	begin, params := bridgeproto.CmdArtifactBegin, map[string]any{"size": pin.Size, "sha256": pin.SHA256, "filename": filename}
	if model == bridgeproto.SleepModel {
		begin = bridgeproto.CmdSleepArtifactBegin
	} else {
		params["model"] = model
	}
	e, err := b.ask(t, begin, params)
	if err != nil {
		return nil, err
	}
	var begun struct {
		TransferID string `json:"transferId"`
	}
	if json.Unmarshal(e.RawResult(), &begun) != nil || begun.TransferID == "" {
		return nil, errors.New("the bridge began no transfer")
	}
	for offset := 0; offset < len(image); {
		part := image[offset:min(offset+chunkBytes, len(image))]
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
		b.progress(t, bridgeproto.KindProgress, stageSending, offset, len(image))
	}
	e, err = b.ask(t, bridgeproto.CmdArtifactFinish, map[string]any{"transferId": begun.TransferID})
	if err != nil {
		return nil, err
	}
	var done struct {
		ArtifactID string `json:"artifactId"`
		SHA256     string `json:"sha256"`
	}
	if json.Unmarshal(e.RawResult(), &done) != nil || done.ArtifactID == "" || done.SHA256 != pin.SHA256 {
		return nil, errors.New("the bridge did not take the image")
	}
	out, _ := e.Browser()
	return out.Result, nil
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
