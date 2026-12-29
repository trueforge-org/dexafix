package matapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

func TestTheClientSendsAnAcceptedLiveFrameBehindTheYowSecret(t *testing.T) {
	var got matapi.LiveFrame
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != matapi.PathLiveFrame || r.Header.Get(yowapi.HeaderYow) != secret ||
			r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	srv := httptest.NewServer(h)
	defer srv.Close()
	c, err := matapi.New(srv.URL, nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	in := matapi.LiveFrame{Mat: "001122AABBCC", Frame: matlive.Frame{Version: 1, TxSeq: 7, HR2: 61}, Missing: 2, Rebooted: true, At: 123}
	for _, cl := range []*matapi.Client{c, matapi.InProcess(h, secret)} {
		if err := cl.SendLiveFrame(context.Background(), in); err != nil {
			t.Fatal(err)
		}
		if got != in {
			t.Fatalf("got %+v, want %+v", got, in)
		}
	}
}

func TestAnAnswerOtherThan200OrAnUnreachableApiIsUnavailable(t *testing.T) {
	answer := func(code int) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) })
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	down, err := matapi.New(gone.URL, nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	for name, cl := range map[string]*matapi.Client{
		"unreachable": down,
		"refused":     matapi.InProcess(answer(401), secret),
		"failing":     matapi.InProcess(answer(500), secret),
	} {
		t.Run(name, func(t *testing.T) {
			if err := cl.SendLiveFrame(context.Background(), matapi.LiveFrame{}); !errors.Is(err, matapi.ErrUnavailable) {
				t.Fatalf("got %v", err)
			}
		})
	}
}
