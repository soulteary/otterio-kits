package sio

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

type failingSIOReader struct{ err error }

func (r failingSIOReader) Read([]byte) (int, error) { return 0, r.err }

func TestV20EncryptReaderHandlesFirstBlockFailures(t *testing.T) {
	config := Config{Key: bytes.Repeat([]byte{5}, 32), MinVersion: Version20, MaxVersion: Version20}
	failure := errors.New("input stopped")
	for _, tc := range []struct {
		name   string
		input  io.Reader
		buffer int
	}{
		{"first byte", failingSIOReader{failure}, 64},
		{"after first byte with a small buffer", io.MultiReader(strings.NewReader("a"), failingSIOReader{failure}), 64},
		{"after first byte with a full buffer", io.MultiReader(strings.NewReader("a"), failingSIOReader{failure}), maxPackageSize},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := EncryptReader(tc.input, config)
			if err != nil {
				t.Fatal(err)
			}
			out := make([]byte, tc.buffer)
			if n, err := r.Read(out); n != 0 || !errors.Is(err, failure) {
				t.Fatalf("interrupted first block = %d, %v", n, err)
			}
		})
	}
}

func TestV20SmallOutputReturnsFinalPackageAndEOF(t *testing.T) {
	config := Config{Key: bytes.Repeat([]byte{5}, 32), MinVersion: Version20, MaxVersion: Version20}
	const plaintext = "tail"
	r, err := EncryptReader(strings.NewReader(plaintext), config)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]byte, 64)
	n, err := r.Read(out)
	if n != len(plaintext)+headerSize+tagSize || !errors.Is(err, io.EOF) {
		t.Fatalf("final package = %d, %v", n, err)
	}
	if p, err := DecryptBuffer(nil, out[:n], config); err != nil || string(p) != plaintext {
		t.Fatalf("final decrypted package = %q, %v", p, err)
	}
	if n, err := r.Read(out); n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("read after EOF = %d, %v", n, err)
	}
}

func TestDecryptReaderAtRejectsInvalidOffsets(t *testing.T) {
	for _, version := range []byte{Version10, Version20} {
		config := Config{Key: bytes.Repeat([]byte{5}, 32), MinVersion: version, MaxVersion: version}
		r, err := DecryptReaderAt(bytes.NewReader(nil), config)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]byte, 8)
		if n, err := r.ReadAt(out, -1); n != 0 || err == nil || !strings.Contains(err.Error(), "negative") {
			t.Errorf("version %x negative offset = %d, %v", version, n, err)
		}
		if n, err := r.ReadAt(out, 1<<48); n != 0 || !errors.Is(err, errUnexpectedSize) {
			t.Errorf("version %x offset exceeds maximum file size = %d, %v", version, n, err)
		}
	}
}

func TestDecryptReaderAtPreservesVersionProbeErrors(t *testing.T) {
	config := Config{Key: bytes.Repeat([]byte{5}, 32)}
	for _, tc := range []struct {
		name string
		data []byte
		want error
	}{
		{"empty ciphertext", nil, io.EOF},
		{"unknown version", []byte{0xff}, errUnsupportedVersion},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := DecryptReaderAt(bytes.NewReader(tc.data), config)
			if err != nil {
				t.Fatal(err)
			}
			if n, err := r.ReadAt(make([]byte, 1), 0); n != 0 || !errors.Is(err, tc.want) {
				t.Fatalf("version probe = %d, %v; want %v", n, err, tc.want)
			}
		})
	}
}

type failingSIOCloser struct {
	bytes.Buffer
	err error
}

func (w *failingSIOCloser) Close() error { return w.err }

func TestStreamWritersReturnDestinationCloseError(t *testing.T) {
	failure := errors.New("destination commit failed")
	for _, version := range []byte{Version10, Version20} {
		cfg := Config{Key: bytes.Repeat([]byte{5}, 32), MinVersion: version, MaxVersion: version}
		destination := &failingSIOCloser{err: failure}
		w, err := EncryptWriter(destination, cfg)
		if err != nil {
			t.Fatal(err)
		}
		const plaintext = "file content"
		if _, err := io.WriteString(w, plaintext); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); !errors.Is(err, failure) {
			t.Fatalf("encryption destination close = %v", err)
		}
		verifyDecryptionDestinationClose(t, cfg, destination.Bytes(), plaintext, failure)
	}
}

func verifyDecryptionDestinationClose(t *testing.T, cfg Config, encrypted []byte, want string, failure error) {
	t.Helper()
	destination := &failingSIOCloser{err: failure}
	w, err := DecryptWriter(destination, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(encrypted); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); !errors.Is(err, failure) || destination.String() != want {
		t.Fatalf("decryption destination = %q, close = %v", destination.String(), err)
	}
}
