package crc64nvme

import (
	"bytes"
	"encoding"
	"encoding/binary"
	"hash/crc64"
	"testing"
)

func TestDigestRestoresAndContinuesNVMEChecksum(t *testing.T) {
	data := []byte("123456789")
	const want = 0xae8b14860a799888
	h := New()
	if h.BlockSize() != 1 || h.Size() != 8 {
		t.Fatalf("digest dimensions = %d, %d", h.BlockSize(), h.Size())
	}
	if n, err := h.Write(data[:4]); err != nil || n != 4 {
		t.Fatalf("write first segment = %d, %v", n, err)
	}
	state, err := h.(encoding.BinaryMarshaler).MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	restored := New()
	if err := restored.(encoding.BinaryUnmarshaler).UnmarshalBinary(state); err != nil {
		t.Fatal(err)
	}
	if _, err := restored.Write(data[4:]); err != nil || restored.Sum64() != want {
		t.Fatalf("restored write = %v, checksum = %016x", err, restored.Sum64())
	}
	if sum := restored.Sum([]byte("crc:")); !bytes.Equal(sum, binary.BigEndian.AppendUint64([]byte("crc:"), want)) {
		t.Fatalf("big-endian appended checksum = %x", sum)
	}
	if got := Update(h.Sum64(), data[4:]); got != want {
		t.Fatalf("incremental checksum = %016x", got)
	}
	restored.Reset()
	if restored.Sum64() != 0 {
		t.Fatalf("checksum after reset = %016x", restored.Sum64())
	}
}

func TestDigestRejectsInvalidStateWithoutChangingChecksum(t *testing.T) {
	h := New()
	if _, err := h.Write([]byte("prefix")); err != nil {
		t.Fatal(err)
	}
	want := h.Sum64()
	foreign := crc64.New(crc64.MakeTable(crc64.ECMA))
	state, err := foreign.(encoding.BinaryMarshaler).MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"missing header", nil},
		{"truncated state", state[:8]},
		{"different polynomial", state},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := h.(encoding.BinaryUnmarshaler).UnmarshalBinary(tc.data); err == nil || h.Sum64() != want {
				t.Fatalf("restore = %v, checksum %016x; want unchanged %016x", err, h.Sum64(), want)
			}
		})
	}
}
