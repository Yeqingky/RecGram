package telegram

import "testing"

func TestFileSizeLimit(t *testing.T) {
	cases := []struct {
		premium     bool
		premium4GB  bool
		expectedMiB int64
	}{
		{false, false, 2000},
		{false, true, 2000},
		{true, false, 2000},
		{true, true, 4000},
	}
	for _, tc := range cases {
		got := fileSizeLimit(tc.premium, tc.premium4GB)
		want := tc.expectedMiB * 1024 * 1024
		if got != want {
			t.Fatalf("fileSizeLimit(%v, %v) = %d, want %d MiB", tc.premium, tc.premium4GB, got, tc.expectedMiB)
		}
	}
}
