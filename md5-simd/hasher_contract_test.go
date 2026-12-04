package md5simd

import (
	"bytes"
	"crypto/md5"
	"testing"
)

func TestHasherDimensionsAndAppendSemantics(t *testing.T) {
	server := NewServer()
	defer server.Close()
	for _, makeHash := range []func() Hasher{server.NewHash, (&fallbackServer{}).NewHash} {
		h := makeHash()
		func() {
			defer h.Close()
			testHasherWrites(t, h)
		}()
	}
}

func testHasherWrites(t *testing.T, h Hasher) {
	t.Helper()
	if h.Size() != md5.Size || h.BlockSize() != md5.BlockSize {
		t.Fatalf("MD5 digest dimensions = %d, %d", h.Size(), h.BlockSize())
	}
	input := bytes.Repeat([]byte{9}, md5.BlockSize+1)
	for _, part := range [][]byte{nil, input[:10], input[10:]} {
		if n, err := h.Write(part); n != len(part) || err != nil {
			t.Fatalf("write = %d, %v", n, err)
		}
	}
	expect := md5.Sum(input)
	if got := h.Sum([]byte("sum:")); !bytes.Equal(got, append([]byte("sum:"), expect[:]...)) {
		t.Fatalf("stream sum = %x, want %x", got, expect)
	}
}
