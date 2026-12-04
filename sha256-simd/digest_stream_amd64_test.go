//go:build !noasm && !appengine && gc

package sha256

import (
	"bytes"
	"crypto/sha256"
	"hash"
	"testing"
)

func TestDigestAcceptsSplitBlocksAndReset(t *testing.T) {
	var h hash.Hash
	if hasAvx512 {
		h = NewAvx512(NewAvx512Server())
	} else {
		h = New()
	}
	if h.Size() != sha256.Size || h.BlockSize() != sha256.BlockSize {
		t.Fatalf("SHA-256 digest dimensions = %d, %d", h.Size(), h.BlockSize())
	}
	body := bytes.Repeat([]byte{4}, sha256.BlockSize)
	for _, p := range [][]byte{body[:10], body[10:]} {
		if n, err := h.Write(p); n != len(p) || err != nil {
			t.Fatalf("split write = %d, %v", n, err)
		}
	}
	expected := sha256.Sum256(body)
	for range 2 {
		if got := h.Sum(nil); !bytes.Equal(got, expected[:]) {
			t.Fatalf("split digest = %x, want %x", got, expected)
		}
	}
	if hasAvx512 {
		if n, err := h.Write([]byte("late")); n != 0 || err == nil {
			t.Fatalf("finalized AVX512 digest accepted a write: %d, %v", n, err)
		}
	}
	h.Reset()
	expected = sha256.Sum256(nil)
	if got := h.Sum(nil); !bytes.Equal(got, expected[:]) {
		t.Fatalf("digest after reset = %x, want %x", got, expected)
	}
}
