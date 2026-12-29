package bridgeproto

import (
	"bytes"
	"encoding/json"
)

// Event is a message of the bridge. The raw members are as the bridge sent them and may carry the
// scale's secret: only the Browser, Snapshot and Operation forms may leave the server.
type Event struct {
	Kind                  string
	ID, OperationID, Name string
	ReplyTo               string
	DeviceID              *string
	ConnectionGeneration  *int64
	Sequence              int64

	snapshot, result, progress, candidate, failure json.RawMessage
}

// Pong is the reply to a ping.
func Pong() []byte {
	return marshal(map[string]any{"protocol": Protocol, "version": Version, "kind": KindPong})
}

// ParseEvent reads a message of the bridge. ErrNotJSON and ErrProtocol close the socket; any other
// error drops the message. Members it does not know are dropped.
func ParseEvent(raw []byte) (Event, error) {
	m, err := decodeObject(raw)
	if err != nil {
		return Event{}, err
	}
	protocol, _ := jsonString(m["protocol"])
	if version, _ := jsonInt(m["version"]); protocol != Protocol || version != Version {
		return Event{}, ErrProtocol
	}
	var e Event
	e.Kind, _ = jsonString(m["kind"])
	e.ID, _ = jsonString(m["id"])
	e.OperationID, _ = jsonString(m["operationId"])
	e.Name, _ = jsonString(m["name"])
	e.ReplyTo, _ = jsonString(m["replyTo"])
	if s, ok := jsonString(m["deviceId"]); ok {
		e.DeviceID = &s
	}
	if n, ok := jsonInt(m["connectionGeneration"]); ok {
		e.ConnectionGeneration = &n
	}
	e.Sequence, _ = jsonInt(m["sequence"])
	e.snapshot, e.result, e.progress, e.candidate, e.failure = m["snapshot"], m["result"], m["progress"], m["candidate"], m["error"]
	needs := map[string]json.RawMessage{
		KindHello: e.snapshot, KindSnapshot: e.snapshot, KindAccepted: e.progress, KindProgress: e.progress,
		KindCandidate: e.candidate, KindResult: e.result, KindError: e.failure,
	}
	switch e.Kind {
	case KindPing:
		return e, nil
	case KindHello, KindSnapshot:
	case KindAccepted, KindProgress, KindCandidate, KindResult, KindError:
		if !ValidID(e.ID) || !ValidID(e.OperationID) || !IsCommand(e.Name) {
			return Event{}, ErrInvalid
		}
	default:
		return Event{}, ErrUnknownKind
	}
	if !bytes.HasPrefix(needs[e.Kind], []byte("{")) {
		return Event{}, ErrInvalid
	}
	return e, nil
}

// RawResult is the result of a result event as the bridge sent it, unfiltered. It is for the
// server's own commands: a panel gets what Browser lets through.
func (e Event) RawResult() json.RawMessage { return e.result }

// Final reports whether the event ends its command.
func (e Event) Final() bool { return e.Kind == KindResult || e.Kind == KindError }

// filtered applies a shape to a raw member; nil when nothing may pass.
func filtered(raw json.RawMessage, s shape) json.RawMessage {
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&v) != nil {
		return nil
	}
	out, ok := s(v)
	if !ok {
		return nil
	}
	return marshal(out)
}

// BrowserEvent is an event as relayed to a browser.
type BrowserEvent struct {
	Protocol             string          `json:"protocol"`
	Version              int             `json:"version"`
	Kind                 string          `json:"kind"`
	ID                   string          `json:"id"`
	OperationID          string          `json:"operationId"`
	Name                 string          `json:"name"`
	DeviceID             *string         `json:"deviceId,omitempty"`
	ConnectionGeneration *int64          `json:"connectionGeneration,omitempty"`
	Progress             json.RawMessage `json:"progress,omitempty"`
	Candidate            json.RawMessage `json:"candidate,omitempty"`
	Result               json.RawMessage `json:"result,omitempty"`
	Error                json.RawMessage `json:"error,omitempty"`
}

// Browser returns the event as the browser may see it: only the allow-listed members of its kind
// and command, without replyTo. ok is false for the kinds that are not relayed (hello, snapshot and
// ping: see Snapshot).
func (e Event) Browser() (BrowserEvent, bool) {
	b := BrowserEvent{Protocol: Protocol, Version: Version, Kind: e.Kind, ID: e.ID, OperationID: e.OperationID, Name: e.Name,
		DeviceID: e.DeviceID, ConnectionGeneration: e.ConnectionGeneration}
	switch e.Kind {
	case KindAccepted, KindProgress:
		b.Progress = filtered(e.progress, operationShape)
	case KindCandidate:
		b.Candidate = filtered(e.candidate, candidateShape)
	case KindResult:
		b.Result = filtered(e.result, resultShape(e.Name))
	case KindError:
		b.Error = filtered(e.failure, errorShape)
	default:
		return BrowserEvent{}, false
	}
	return b, true
}

// Snapshot returns the filtered snapshot of a hello or snapshot event, or of a bridge.describe
// result.
func (e Event) Snapshot() (json.RawMessage, bool) {
	var raw json.RawMessage
	switch {
	case e.Kind == KindHello || e.Kind == KindSnapshot:
		raw = e.snapshot
	case e.Kind == KindResult && e.Name == CmdDescribe:
		raw = e.result
	default:
		return nil, false
	}
	out := filtered(raw, snapshotShape)
	return out, out != nil
}

// Operation returns, for the events of firmware.install and sleep.install, the operation every signed-in panel
// follows (also one that did not start it), filtered.
//
// yow:mirror server/ts/bridge.ts#message
func (e Event) Operation() (json.RawMessage, bool) {
	if e.Name != CmdFirmwareInstall && e.Name != CmdSleepInstall {
		return nil, false
	}
	var raw json.RawMessage
	switch e.Kind {
	case KindAccepted, KindProgress:
		raw = e.progress
	case KindResult:
		raw = marshal(map[string]any{"operationId": e.OperationID, "name": e.Name, "state": "complete", "result": e.result})
	case KindError:
		raw = marshal(map[string]any{"operationId": e.OperationID, "name": e.Name, "state": "failed", "error": e.failure})
	default:
		return nil, false
	}
	return filtered(raw, operationShape), true
}

// The kinds of the messages the server itself sends on the UI socket, beside the relayed events.
const (
	UIReady      = "ready"      // first message: ClientID and the status
	UIConnection = "connection" // the bridge or its snapshot changed
	UIOperation  = "operation"  // a firmware update moved
)

// UIMessage is such a message.
type UIMessage struct {
	Kind      string          `json:"kind"`
	ClientID  string          `json:"clientId,omitempty"`
	Connected bool            `json:"connected"`
	HelperID  string          `json:"helperId,omitempty"`
	Snapshot  json.RawMessage `json:"snapshot,omitempty"`
	Operation json.RawMessage `json:"operation,omitempty"`
}

// commandMembers are the members of a command that the bridge repeats in the events about it.
var commandMembers = []string{"id", "operationId", "name", "deviceId", "connectionGeneration", "replyTo"}

// BridgeMessage encodes a message of the bridge: the envelope, the kind, those members of command
// that an event repeats (command may be nil) and the given members.
//
// yow:mirror bridge/src/yow_bridge/application.py#Application.emit
func BridgeMessage(kind string, command map[string]json.RawMessage, members map[string]any) []byte {
	m := map[string]any{"protocol": Protocol, "version": Version, "kind": kind}
	for k, v := range members {
		m[k] = v
	}
	for _, k := range commandMembers {
		if v, ok := command[k]; ok {
			m[k] = v
		}
	}
	return marshal(m)
}
