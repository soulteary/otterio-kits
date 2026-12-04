package sha256

import (
	"bytes"
	"crypto/sha256"
	"encoding"
	"testing"
)

func TestDigestRejectsMalformedStateWithoutChangingSum(t *testing.T) {
	h := &digest{}
	h.Reset()
	if _, err := h.Write([]byte("prefix")); err != nil {
		t.Fatal(err)
	}
	original := h.Sum(nil)
	ref := sha256.New224()
	state, err := ref.(encoding.BinaryMarshaler).MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := h.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		input []byte
	}{
		{"wrong variant", state},
		{"truncated state", encoded[:len(encoded)-1]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := h.UnmarshalBinary(tc.input); err == nil || !bytes.Equal(h.Sum(nil), original) {
				t.Fatalf("state rejection = %v, checksum %x; want %x", err, h.Sum(nil), original)
			}
		})
	}
}
