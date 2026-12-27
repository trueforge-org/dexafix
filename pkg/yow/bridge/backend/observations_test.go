package bridgebackend

import (
	"encoding/json"
	"testing"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

func TestScaleObservationsNeedAMatchingSuccessfulProbe(t *testing.T) {
	h := &helperConn{line: &line{pending: map[string]pending{}}}
	probe := pending{conn: h, name: bridgeproto.CmdProbe, operation: "op"}
	reply := bridgeproto.BrowserEvent{ID: "probe", Kind: bridgeproto.KindResult, Name: bridgeproto.CmdProbe, OperationID: "op",
		Result: json.RawMessage(`{"mac":"aa:bb:cc:dd:ee:ff","model":" WBS06 ","name":"Bad\nname","firmwareVersion":0,"supported":false,"transport":"unexpected","secret":"not retained"}`)}
	got, ok := observationReply(h, reply, probe)
	if !ok || got.MAC != "AABBCCDDEEFF" || got.Model != "WBS06" || got.Name != "" || got.Transport != "" ||
		got.Firmware == nil || *got.Firmware != 0 || got.Supported == nil || *got.Supported || got.Bootloader != nil {
		t.Fatalf("unexpected observation: %+v, %v", got, ok)
	}

	get := pending{conn: h, name: bridgeproto.CmdOperationGet, operation: "lookup", target: "op"}
	outer := bridgeproto.BrowserEvent{Kind: bridgeproto.KindResult, Name: bridgeproto.CmdOperationGet, OperationID: "lookup", Result: marshal(reply)}
	if _, ok := observationReply(h, outer, get); ok {
		t.Fatal("an already-settled probe was recorded again")
	}
	h.line.pending[reply.ID] = probe
	if _, ok := observationReply(h, outer, get); !ok {
		t.Fatal("a pending probe recovered from operation.get was not recorded")
	}
	get.target = "other"
	if _, ok := observationReply(h, outer, get); ok {
		t.Fatal("an unrelated recovered reply was recorded")
	}
	if _, ok := observationReply(&helperConn{}, reply, probe); ok {
		t.Fatal("a reply from a different socket was recorded")
	}
	for _, result := range []string{`null`, `{"mac":"scanner-platform-id"}`, `{"firmwareVersion":"not a number"}`} {
		reply.Result = json.RawMessage(result)
		if _, ok := observationReply(h, reply, probe); ok {
			t.Errorf("recorded malformed identity %s", result)
		}
	}
	reply.Kind = bridgeproto.KindError
	if _, ok := observationReply(h, reply, probe); ok {
		t.Fatal("a failed probe was recorded")
	}
}
