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
	matproto "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
)

func roundTrip(t *testing.T, path, query string, body string) (*matproto.Request, *matproto.Request, matapi.Request) {
	t.Helper()
	p, err := matproto.Parse("POST", path, query, "", []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(matapi.FromProto(path, p))
	if err != nil {
		t.Fatal(err)
	}
	var dto matapi.Request
	if err := json.Unmarshal(raw, &dto); err != nil {
		t.Fatal(err)
	}
	return p, dto.Proto(), dto
}

func keys(d matapi.Request) (out []string) {
	for _, f := range d.Fields {
		out = append(out, f.Key)
	}
	return out
}

func TestAParsedRequestCrossesTheLinkWithoutLossAndWithoutItsSecretsInTheFields(t *testing.T) {
	cases := []struct {
		name, path, query, body string
		fields                  []string
	}{
		{"login", "/session", "appliver=129", "action=new&auth=00:24:e4:aa:00:01&hash=abc&hashmethod=sha256&currentfw=129", []string{"appliver", "action", "currentfw"}},
		{"summary", "/maint", "", "action=store&sessionid=s1&source=1&type=1&mac=00:24:e4:aa:00:01&data=%7B%7D", []string{"action", "source", "type", "mac"}},
		{"csv", "/maint", "", "action=store&sessionid=s1&source=1&type=4&data=a%0Ab", []string{"action", "source", "type"}},
		{"measure", "/v2/measure", "", "action=storewamhf&sessionid=s1&userid=7&measuregrps=%5B%5D", []string{"action", "userid"}},
		{"event data stays", "/v2/event", "", "action=fire&sessionid=s1&data=%7B%22a%22%3A%22+%26%3D%25%22%7D&x=1&x=2", []string{"action", "data", "x", "x"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, got, dto := roundTrip(t, c.path, c.query, c.body)
			if !reflect.DeepEqual(keys(dto), c.fields) || dto.Route != c.path {
				t.Fatalf("fields %v", keys(dto))
			}
			for _, k := range c.fields {
				if !reflect.DeepEqual(got.Form.GetAll(k), p.Form.GetAll(k)) {
					t.Errorf("field %s: %q, want %q", k, got.Form.GetAll(k), p.Form.GetAll(k))
				}
			}
			p.Form = got.Form // compared field by field above
			if !reflect.DeepEqual(got, p) {
				t.Errorf("got %+v\nwant %+v", got, p)
			}
		})
	}
}

func TestABinaryUploadKeepsItsBytes(t *testing.T) {
	p, err := matproto.Parse("POST", "/maint", "action=store&format=bin", "s9", []byte{0, 255, 7})
	if err != nil {
		t.Fatal(err)
	}
	got := matapi.FromProto("/maint", p).Proto()
	if string(got.Binary) != string([]byte{0, 255, 7}) || got.SessionID != "s9" {
		t.Fatalf("%+v", got)
	}
}

const secret = "0123456789abcdef0123456789abcdef"

func TestTheClientSendsTheSecretAndTheRequestIdAndReadsTheAnswer(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in matapi.Request
		_ = json.NewDecoder(r.Body).Decode(&in)
		if r.Method != "POST" || r.URL.Path != matapi.PathRequest || r.Header.Get(yowapi.HeaderYow) != secret ||
			r.Header.Get(matapi.HeaderRequestID) != "id1" || r.Header.Get("Content-Type") != "application/json" || in.Route != "/once" {
			w.WriteHeader(401)
			return
		}
		_ = json.NewEncoder(w).Encode(matapi.Response{Status: 200, Body: []byte("b"), Headers: []matproto.Header{{Name: "X-Yow-A", Value: "1"}}})
	})
	srv := httptest.NewServer(h)
	defer srv.Close()
	remote, err := matapi.New(srv.URL+"/", nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []*matapi.Client{remote, matapi.InProcess(h, secret)} {
		out, err := c.Call(context.Background(), "id1", matapi.Request{Route: "/once"})
		if err != nil || out.Status != 200 || string(out.Body) != "b" || len(out.Headers) != 1 {
			t.Fatalf("%v %+v", err, out)
		}
	}
}

func TestEveryFailureOfTheLinkIsUnavailable(t *testing.T) {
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
		"garbage":     matapi.InProcess(answer(200, `{"status":200,`), secret),
	} {
		t.Run(name, func(t *testing.T) {
			out, err := c.Call(context.Background(), "id", matapi.Request{})
			if !errors.Is(err, matapi.ErrUnavailable) || out.Status != 0 {
				t.Fatalf("%v %+v", err, out)
			}
		})
	}
}

func TestTheBackendAddressMustBeAnHTTPURL(t *testing.T) {
	for _, base := range []string{"", "api:8081", "ftp://api", "http://", "http://%zz"} {
		if _, err := matapi.New(base, nil, secret); err == nil {
			t.Errorf("%q was accepted", base)
		}
	}
}
