package highwayhash

import (
	"bytes"
	"encoding/binary"
	"hash"
	"testing"
)

func TestStreamHashesAcrossBlockBoundaries(t *testing.T) {
	data, key := make([]byte, 107), make([]byte, Size)
	for i := range data {
		data[i] = byte(i)
	}
	for i := range key {
		key[i] = byte(i + 1)
	}
	full, mid := Sum(data, key), Sum128(data, key)
	short := binary.LittleEndian.AppendUint64(nil, Sum64(data, key))
	for _, tc := range []struct {
		name string
		make func([]byte) (hash.Hash, error)
		want []byte
	}{
		{"256", New, full[:]},
		{"128", New128, mid[:]},
		{"64", func(key []byte) (hash.Hash, error) { return New64(key) }, short},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A short buffer must survive a second short write, then flush into
			// complete blocks without losing the last partial block.
			h, err := tc.make(key)
			if err != nil {
				t.Fatal(err)
			}
			if h.BlockSize() != 32 || h.Size() != len(tc.want) {
				t.Fatalf("stream block size = %d, digest size = %d", h.BlockSize(), h.Size())
			}
			for _, b := range [][]byte{data[:3], data[3:8], data[8:100], data[100:]} {
				if n, err := h.Write(b); err != nil || n != len(b) {
					t.Fatalf("stream write = %d, %v", n, err)
				}
			}
			if got := h.Sum([]byte("sum:")); !bytes.Equal(got, append([]byte("sum:"), tc.want...)) {
				t.Fatalf("stream sum = %x, want %x", got, tc.want)
			}
			h.Reset()
			if n, err := h.Write(data); err != nil || n != len(data) || !bytes.Equal(h.Sum(nil), tc.want) {
				t.Fatalf("stream after reset = %d, %v, %x", n, err, h.Sum(nil))
			}
		})
	}
}

func TestHashRejectsIncorrectKeyLength(t *testing.T) {
	for _, n := range []int{0, Size - 1, Size + 1} {
		key := make([]byte, n)
		if _, err := New(key); err != errKeySize {
			t.Errorf("New with %d-byte key: %v", n, err)
		}
		if _, err := New128(key); err != errKeySize {
			t.Errorf("New128 with %d-byte key: %v", n, err)
		}
		if _, err := New64(key); err != errKeySize {
			t.Errorf("New64 with %d-byte key: %v", n, err)
		}
	}
	for _, tc := range []struct {
		name string
		sum  func()
	}{
		{"256", func() { Sum(nil, nil) }},
		{"128", func() { Sum128(nil, nil) }},
		{"64", func() { Sum64(nil, nil) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if got := recover(); got != errKeySize {
					t.Fatalf("hash panic = %v, want %v", got, errKeySize)
				}
			}()
			tc.sum()
		})
	}
}
