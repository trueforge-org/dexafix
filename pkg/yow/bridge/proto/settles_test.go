package bridgeproto

import "testing"

func TestAReplyToOperationGetSettlesOnlyAFinishedOperation(t *testing.T) {
	get := func(kind, member, value string) Event {
		t.Helper()
		e, err := ParseEvent([]byte(`{"protocol":"yow.bridge","version":1,"kind":"` + kind + `","id":"g","operationId":"o-g","name":"operation.get","` + member + `":` + value + `}`))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	for name, tc := range map[string]struct {
		e    Event
		want bool
	}{
		"finished":        {get("result", "result", `{"kind":"result","operationId":"o-1"}`), true},
		"failed":          {get("result", "result", `{"kind":"error","operationId":"o-1"}`), true},
		"unknown":         {get("error", "error", `{}`), true},
		"running":         {get("result", "result", `{"kind":"progress","operationId":"o-1"}`), false},
		"another":         {get("result", "result", `{"kind":"result","operationId":"o-2"}`), false},
		"no event at all": {get("result", "result", `{"kind":7}`), false},
		"progress":        {get("progress", "progress", `{}`), false},
	} {
		if got := tc.e.Settles("o-1"); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
