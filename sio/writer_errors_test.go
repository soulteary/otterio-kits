package sio

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

type failingStream struct {
	err     error
	closed  bool
	writeTo int
}

func (s *failingStream) Write([]byte) (int, error) { return s.writeTo, s.err }

func (s *failingStream) Close() error {
	s.closed = true
	return errors.New("stream close failed")
}

func TestEncryptionWriterRetainsFirstWriteError(t *testing.T) {
	failure := errors.New("destination write failed")
	for _, mode := range []struct {
		name string
		v    byte
	}{{"version 1", Version10}, {"version 2", Version20}} {
		t.Run(mode.name, func(t *testing.T) {
			for _, first := range []int{0, 1} {
				stream := &failingStream{err: failure}
				config := Config{Key: bytes.Repeat([]byte{7}, 32), MinVersion: mode.v, MaxVersion: mode.v}
				w, err := EncryptWriter(stream, config)
				if err != nil {
					t.Fatal(err)
				}
				if first != 0 {
					if n, err := w.Write([]byte("x")); n != 1 || err != nil {
						t.Fatalf("buffer first byte: %d, %v", n, err)
					}
				}
				if _, err := w.Write(bytes.Repeat([]byte{1}, maxPayloadSize+1)); !errors.Is(err, failure) {
					t.Fatalf("write error = %v", err)
				}
				if n, err := w.Write([]byte("retry")); n != 0 || !errors.Is(err, failure) {
					t.Fatalf("retry after failure = %d, %v", n, err)
				}
				if err := w.Close(); !errors.Is(err, failure) || !stream.closed {
					t.Fatalf("close = %v, destination closed = %v", err, stream.closed)
				}
			}
		})
	}
}

func TestDecryptionWriterRejectsTruncatedFinalPackage(t *testing.T) {
	for _, mode := range []struct {
		name string
		v    byte
	}{{"version 1", Version10}, {"version 2", Version20}} {
		t.Run(mode.name, func(t *testing.T) {
			config := Config{Key: bytes.Repeat([]byte{7}, 32), MinVersion: mode.v, MaxVersion: mode.v}
			var cipher bytes.Buffer
			if _, err := Encrypt(&cipher, bytes.NewBufferString("protect this record"), config); err != nil {
				t.Fatal(err)
			}
			for _, size := range []int{headerSize, cipher.Len() - 1} {
				var plaintext bytes.Buffer
				w, err := DecryptWriter(&plaintext, config)
				if err != nil {
					t.Fatal(err)
				}
				for _, p := range [][]byte{cipher.Bytes()[:4], cipher.Bytes()[4:size]} {
					if n, err := w.Write(p); n != len(p) || err != nil {
						t.Fatalf("buffer partial ciphertext = %d, %v", n, err)
					}
				}
				if err := w.Close(); err == nil || plaintext.Len() != 0 {
					t.Fatalf("truncated final package = %v, plaintext length = %d", err, plaintext.Len())
				}
			}
		})
	}
}

func TestDecryptionWriterPropagatesDestinationFailure(t *testing.T) {
	for _, mode := range []struct {
		name string
		v    byte
	}{{"version 1", Version10}, {"version 2", Version20}} {
		t.Run(mode.name, func(t *testing.T) {
			config := Config{Key: bytes.Repeat([]byte{7}, 32), MinVersion: mode.v, MaxVersion: mode.v}
			var cipher bytes.Buffer
			payload := bytes.Repeat([]byte{3}, maxPayloadSize+1)
			if _, err := Encrypt(&cipher, bytes.NewReader(payload), config); err != nil {
				t.Fatal(err)
			}
			for _, split := range []bool{false, true} {
				stream := &failingStream{writeTo: 1}
				w, err := DecryptWriter(stream, config)
				if err != nil {
					t.Fatal(err)
				}
				p := cipher.Bytes()
				if split {
					if n, err := w.Write(p[:7]); n != 7 || err != nil {
						t.Fatalf("buffer partial ciphertext = %d, %v", n, err)
					}
					p = p[7:]
				}
				if _, err := w.Write(p); !errors.Is(err, io.ErrShortWrite) {
					t.Fatalf("write error = %v, want io.ErrShortWrite", err)
				}
				if n, err := w.Write(p); n != 0 || !errors.Is(err, io.ErrShortWrite) {
					t.Fatalf("retry after short write = %d, %v", n, err)
				}
				if err := w.Close(); !errors.Is(err, io.ErrShortWrite) || !stream.closed {
					t.Fatalf("close = %v, destination closed = %v", err, stream.closed)
				}
			}
		})
	}
}
