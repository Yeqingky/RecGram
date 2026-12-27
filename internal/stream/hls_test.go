package stream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestRecordHLS(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/master.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1000\nmedia.m3u8\n"))
	})
	mux.HandleFunc("/media.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:5\n" +
			"#EXTINF:1.0,\nseg1.ts\n#EXTINF:1.0,\nseg2.ts\n#EXT-X-ENDLIST\n"))
	})
	mux.HandleFunc("/seg1.ts", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("SEG1")) })
	mux.HandleFunc("/seg2.ts", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("SEG2")) })
	server := httptest.NewServer(mux)
	defer server.Close()

	u, err := url.Parse(server.URL + "/master.m3u8")
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(t.TempDir(), "hls")
	parts, err := Record(context.Background(), Source{URL: u}, base, 1<<30)
	if err != nil {
		t.Fatalf("Record() error = %v", err)
	}
	if len(parts) != 1 || parts[0] != base+".ts" {
		t.Fatalf("parts = %v, want [%q]", parts, base+".ts")
	}
	data, err := os.ReadFile(parts[0])
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "SEG1SEG2" {
		t.Fatalf("content = %q", string(data))
	}
}
