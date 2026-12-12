package recording

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFLVScanChoosesRecoveryWithoutChangingSource(t *testing.T) {
	header := []byte{'F', 'L', 'V', 1, 5, 0, 0, 0, 12, 1, 2, 3, 0, 0, 0, 0}
	frame := []byte{0x17, 1, 0, 0, 0}
	enhanced := []byte{0x90, 'h', 'v', 'c', '1'}
	audio := []byte{0xaf, 1, 0}
	healthy := appendFLVTag(header, 18, 0, make([]byte, 600<<10))
	healthy = appendFLVTag(healthy, 9, 0, frame)
	healthy = appendFLVTag(healthy, 9, 100, frame)
	healthy = appendFLVTag(healthy, 8, 90, audio)
	healthy = appendFLVTag(healthy, 8, 0, []byte{0xaf, 0})
	healthy = appendFLVTag(healthy, 9, 0, []byte{0x90, 'a', 'v', 'c', '1'})
	healthy = healthy[:len(healthy):len(healthy)]
	for _, test := range []struct {
		name    string
		data    []byte
		recover bool
	}{
		{"unrecognized", []byte("unrecognized"), false},
		{"short header", header[:5], false},
		{"partial prefix", header[:12], false},
		{"interleaved tracks and repeated headers", healthy, false},
		{"audio only", appendFLVTag(header, 8, 0, audio), false},
		{"codec switch", appendFLVTag(healthy, 9, 120, enhanced), true},
		{"backward video", appendFLVTag(healthy, 9, 95, frame), true},
		{"duplicate video", appendFLVTag(healthy, 9, 100, frame), true},
		{"backward audio", appendFLVTag(healthy, 8, 89, audio), true},
		{"partial tag header", append(healthy, 9, 0), true},
		{"partial tag payload", healthy[:len(healthy)-6], true},
		{"partial trailer", healthy[:len(healthy)-1], true},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := filepath.Join(t.TempDir(), "sample.flv")
			if err := os.WriteFile(source, test.data, 0600); err != nil {
				t.Fatal(err)
			}
			if err := scanFLV(t.Context(), source); needsFLVRecovery(err) != test.recover || !test.recover && err != nil {
				t.Fatalf("want recovery = %v, got %v", test.recover, err)
			}
			if got, err := os.ReadFile(source); err != nil || !bytes.Equal(got, test.data) {
				t.Fatal("analysis changed the raw FLV", err)
			}
		})
	}
}

func TestFLVScanStopsOnCancellationAndReadErrors(t *testing.T) {
	source := filepath.Join(t.TempDir(), "sample.flv")
	if err := scanFLV(t.Context(), source); needsFLVRecovery(err) || !errors.Is(err, os.ErrNotExist) {
		t.Fatal("missing source was treated as damaged media", err)
	}
	if err := os.WriteFile(source, []byte{'F', 'L', 'V', 1, 5, 0, 0, 0, 9, 0, 0, 0, 0}, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := scanFLV(ctx, source); needsFLVRecovery(err) || !errors.Is(err, context.Canceled) {
		t.Fatal("canceled analysis did not stop", err)
	}
}
