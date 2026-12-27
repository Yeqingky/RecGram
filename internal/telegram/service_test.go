package telegram

import "testing"

func TestFileSizeLimit(t *testing.T) {
	if got := fileSizeLimit(false); got != 2000*1024*1024 {
		t.Fatalf("fileSizeLimit(false) = %d, want 2000 MiB", got)
	}
	if got := fileSizeLimit(true); got != 4000*1024*1024 {
		t.Fatalf("fileSizeLimit(true) = %d, want 4000 MiB", got)
	}
}
