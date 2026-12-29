package matapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
)

func TestTheClientSendsAFirmwareRequestAndReadsTheImageAnswer(t *testing.T) {
	var got matapi.FirmwareRequest
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != matapi.PathFirmware || r.Header.Get(yowapi.HeaderYow) != secret ||
			r.Header.Get(matapi.HeaderRequestID) != "id-fw" || r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(401)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			w.WriteHeader(400)
			return
		}
		_ = json.NewEncoder(w).Encode(matapi.FirmwareResponse{
			Status: 206, Header: map[string]string{"Content-Range": "bytes 0-1/4", "Content-Length": "2"}, Body: []byte{1, 2},
		})
	})
	srv := httptest.NewServer(h)
	defer srv.Close()
	remote, err := matapi.New(srv.URL+"/", nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	in := matapi.FirmwareRequest{Method: "GET", Path: "/fw/0123456789abcdef", Range: "bytes=0-1", Host: "mat.example", ClientAddr: "192.0.2.1"}
	want := matapi.FirmwareResponse{Status: 206, Header: map[string]string{"Content-Range": "bytes 0-1/4", "Content-Length": "2"}, Body: []byte{1, 2}}
	for _, c := range []*matapi.Client{remote, matapi.InProcess(h, secret)} {
		out, err := c.Firmware(context.Background(), "id-fw", in)
		if err != nil || !reflect.DeepEqual(out, want) {
			t.Fatalf("%v %+v", err, out)
		}
		if got != in {
			t.Fatalf("request %+v, want %+v", got, in)
		}
	}
}

func TestAFirmwareAnswerOtherThan200OrAnUnreachableApiIsUnavailable(t *testing.T) {
	answer := func(code int, body string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(code)
			_, _ = io.WriteString(w, body)
		})
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	down, err := matapi.New(gone.URL, nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]*matapi.Client{
		"unreachable": down,
		"refused":     matapi.InProcess(answer(401, ""), secret),
		"failing":     matapi.InProcess(answer(500, ""), secret),
		"garbage":     matapi.InProcess(answer(200, `{"status":206,`), secret),
	} {
		t.Run(name, func(t *testing.T) {
			out, err := c.Firmware(context.Background(), "id", matapi.FirmwareRequest{})
			if !errors.Is(err, matapi.ErrUnavailable) || out.Status != 0 {
				t.Fatalf("%v %+v", err, out)
			}
		})
	}
}
