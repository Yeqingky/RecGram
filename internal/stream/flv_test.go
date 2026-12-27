package stream

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestParseStreamWritesFLV(t *testing.T) {
	stream := []byte{
		'F', 'L', 'V', 0x01, 0x05, 0x00, 0x00, 0x00, 0x09,
		0x00, 0x00, 0x00, 0x00,
		0x12, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00,
		0x00, 0x00, 0x00, 0x0c,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "video/x-flv")
		_, _ = w.Write(stream)
	}))
	defer server.Close()

	u, err := url.Parse(server.URL + "/live.flv")
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(t.TempDir(), "out")
	paths, err := Record(context.Background(), Source{URL: u}, base, 1<<30)
	if err != nil {
		t.Fatalf("Record() error = %v", err)
	}
	if len(paths) != 1 || paths[0] != base+".flv" {
		t.Fatalf("paths = %v, want [%q]", paths, base+".flv")
	}
	got, err := os.ReadFile(base + ".flv")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(got, []byte{'F', 'L', 'V', 0x01}) {
		t.Fatalf("output is not FLV: %x", got[:4])
	}
	if len(got) < 25 {
		t.Fatalf("output too short: %d", len(got))
	}
}
