package apiclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAPreviewOfAnImportReportsABackendThatIsDownOrTalksNonsense(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("nonsense")) }))
	defer srv.Close()
	c, err := New(srv.URL, nil, "current-secret-0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.HouseholdImportPreview(context.Background(), 1, 1, []byte("{}")); err == nil {
		t.Error("nonsense was accepted")
	}
	srv.Close()
	if _, err := c.HouseholdImportPreview(context.Background(), 1, 1, nil); !errors.Is(err, ErrUnavailable) {
		t.Error(err)
	}
}
