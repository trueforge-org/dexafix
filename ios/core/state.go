package core

import (
	"encoding/json"
)

// state is the JSON of StateJSON. It holds no secret: no credential, token, verifier or scale secret.
type state struct {
	Paired    bool   `json:"paired"`
	Pairing   bool   `json:"pairing"`             // an invitation is being exchanged
	Server    string `json:"server,omitempty"`    // of the pairing
	ExpiresAt int64  `json:"expiresAt,omitempty"` // of the pairing, in Unix seconds
	Running   bool   `json:"running"`             // the bridge tries to reach the server, or did
	Stopped   bool   `json:"stopped"`             // the server refused it: it does not retry by itself
	Connected bool   `json:"connected"`           // the socket to the server is up
	Flashing  bool   `json:"flashing"`
	Error     string `json:"error,omitempty"` // the last failure, as text for a person

	Scale     *scaleState     `json:"scale,omitempty"`     // while running
	Operation *operationState `json:"operation,omitempty"` // the command that runs, or ran last
}

type scaleState struct {
	State    string `json:"state"` // "disconnected" or "connected"
	Found    int    `json:"found"` // scales of the last scan
	Name     string `json:"name,omitempty"`
	Model    string `json:"model,omitempty"`
	Firmware int64  `json:"firmware,omitempty"`
}

type operationState struct {
	Name       string `json:"name"`  // of the bridge contract, such as "firmware.install"
	State      string `json:"state"` // "running", "complete", "failed" or "cancelled"
	Stage      string `json:"stage,omitempty"`
	BytesDone  *int   `json:"bytesDone,omitempty"`
	BytesTotal *int   `json:"bytesTotal,omitempty"`
	Error      string `json:"error,omitempty"`
}

// StateJSON is what the app shows, as one JSON object.
func (b *Bridge) StateJSON() (out string) {
	defer func() {
		if recover() != nil {
			out = "{}"
		}
	}()
	b.mu.Lock()
	client, done := b.client, b.done
	s := state{Pairing: b.pairing, Error: b.notice}
	if b.stored != nil {
		s.Paired, s.Server, s.ExpiresAt = true, b.stored.Server, b.stored.ExpiresAt
	}
	b.mu.Unlock()
	if client != nil {
		c := client.State()
		select {
		case <-done:
			s.Stopped = true
		default:
			s.Running, s.Connected = true, c.Connected
		}
		s.Flashing = c.Flashing
		s.Scale = &scaleState{State: c.Bridge.State, Found: len(c.Bridge.Candidates)}
		if d := c.Bridge.Device; d != nil {
			s.Scale.Name, s.Scale.Model, s.Scale.Firmware = clean(d.Name), d.Model, d.FirmwareVersion
		}
		if op := c.Bridge.ActiveOperation; op != nil {
			s.Operation = &operationState{Name: op.Name, State: op.State, Stage: op.Stage, BytesDone: op.BytesDone, BytesTotal: op.BytesTotal}
			if op.Error != nil {
				s.Operation.Error = clean(op.Error.Message)
			}
		}
	}
	data, _ := json.Marshal(s) // strings, booleans and numbers
	return string(data)
}
