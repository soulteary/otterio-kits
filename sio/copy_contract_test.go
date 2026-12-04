package sio

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

type failingSIODestination struct{ err error }

func (w failingSIODestination) Write([]byte) (int, error) { return 0, w.err }

func TestCopyOperationsPreserveDestinationErrors(t *testing.T) {
	cfg := Config{Key: bytes.Repeat([]byte{7}, 32)}
	failure := errors.New("destination failed")
	dst := failingSIODestination{err: failure}
	const text = "buffered record"
	if n, err := Encrypt(dst, strings.NewReader(text), cfg); n != 0 || !errors.Is(err, failure) {
		t.Fatalf("encrypt = %d, %v", n, err)
	}
	var encrypted bytes.Buffer
	if _, err := Encrypt(&encrypted, strings.NewReader(text), cfg); err != nil {
		t.Fatal(err)
	}
	if n, err := Decrypt(dst, &encrypted, cfg); n != 0 || !errors.Is(err, failure) {
		t.Fatalf("decrypt = %d, %v", n, err)
	}
}

func TestDecryptAPIsRejectMissingKey(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func() error
	}{
		{"stream reader", func() error { _, err := DecryptReader(bytes.NewReader(nil), Config{}); return err }},
		{"random access reader", func() error { _, err := DecryptReaderAt(bytes.NewReader(nil), Config{}); return err }},
		{"buffer", func() error { _, err := DecryptBuffer(nil, nil, Config{}); return err }},
		{"encrypting writer", func() error { _, err := EncryptWriter(io.Discard, Config{}); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); err == nil || !strings.Contains(err.Error(), "invalid key size") {
				t.Fatalf("configuration error = %v", err)
			}
		})
	}
}

func TestDecryptBufferRejectsIncompleteExplicitVersions(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	for _, tc := range []struct {
		name    string
		version byte
		data    []byte
		want    error
	}{
		{"truncated v1 header", Version10, []byte{Version10}, errInvalidPayloadSize},
		{"missing v2 final package", Version20, nil, errUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{Key: key, MinVersion: tc.version, MaxVersion: tc.version}
			if p, err := DecryptBuffer(nil, tc.data, cfg); p != nil || !errors.Is(err, tc.want) {
				t.Fatalf("incomplete ciphertext = %q, %v; want %v", p, err, tc.want)
			}
		})
	}
}
