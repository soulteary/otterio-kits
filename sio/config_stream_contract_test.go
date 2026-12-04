package sio

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestInvalidConfigurationIsRejectedBeforeReading(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	for _, tc := range []struct {
		name string
		cfg  Config
	}{
		{"unknown minimum version", Config{Key: key, MinVersion: 0xff}},
		{"unknown maximum version", Config{Key: key, MaxVersion: 0xff}},
		{"invalid key size", Config{Key: []byte("test")}},
		{"too many cipher suites", Config{Key: key, CipherSuites: []byte{AES_GCM, CHACHA20_POLY1305, AES_GCM}}},
		{"unknown cipher suite", Config{Key: key, CipherSuites: []byte{0xff}}},
		{"payload size is too large", Config{Key: key, PayloadSize: maxPayloadSize + 1}},
		{"minimum version cannot be larger than maximum version", Config{Key: key, MinVersion: Version20, MaxVersion: Version10}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := EncryptReader(iotestFailure{err: errors.New("unexpected read")}, tc.cfg)
			if err == nil || !strings.Contains(err.Error(), tc.name) {
				t.Fatalf("encryption reader error = %v, want %q", err, tc.name)
			}
			if _, err := DecryptWriter(io.Discard, tc.cfg); err == nil || !strings.Contains(err.Error(), tc.name) {
				t.Fatalf("decryption writer error = %v, want %q", err, tc.name)
			}
		})
	}
}

type iotestFailure struct{ err error }

func (r iotestFailure) Read([]byte) (int, error) { return 0, r.err }

func TestEncryptionPropagatesRandomnessFailure(t *testing.T) {
	failure := errors.New("random source interrupted")
	for _, version := range []byte{Version10, Version20} {
		config := Config{
			Key: bytes.Repeat([]byte{1}, 32), MinVersion: version, MaxVersion: version,
			Rand: iotestFailure{err: failure},
		}
		if n, err := Encrypt(io.Discard, strings.NewReader("data"), config); n != 0 || !errors.Is(err, failure) {
			t.Errorf("encrypt version %x = %d, %v", version, n, err)
		}
		if _, err := EncryptWriter(io.Discard, config); !errors.Is(err, failure) {
			t.Errorf("encryption writer version %x = %v", version, err)
		}
	}
}

func TestVersionDetectingDecryptorsReadBothFormats(t *testing.T) {
	for _, tc := range []struct {
		name    string
		version byte
	}{{"version 1", Version10}, {"version 2", Version20}} {
		t.Run(tc.name, func(t *testing.T) {
			const data = "message across several plaintext offsets"
			detect := Config{Key: bytes.Repeat([]byte{0x11}, 32)}
			encode := Config{Key: detect.Key, MinVersion: tc.version, MaxVersion: tc.version}
			var encrypted bytes.Buffer
			if _, err := Encrypt(&encrypted, strings.NewReader(data), encode); err != nil {
				t.Fatal(err)
			}
			if got, err := DecryptBuffer([]byte("prefix:"), encrypted.Bytes(), detect); err != nil || string(got) != "prefix:"+data {
				t.Fatalf("automatic buffer decoding = %q, %v", got, err)
			}
			r, err := DecryptReaderAt(bytes.NewReader(encrypted.Bytes()), detect)
			if err != nil {
				t.Fatal(err)
			}
			if n, err := r.ReadAt(nil, 0); n != 0 || err != nil {
				t.Fatalf("zero-length read = %d, %v", n, err)
			}
			got := make([]byte, 6)
			const offset = 11
			if n, err := r.ReadAt(got, offset); n != len(got) || err != nil || string(got) != data[offset:offset+len(got)] {
				t.Fatalf("random read = %q, %d, %v", got, n, err)
			}
		})
	}
}

func TestVersionDetectingDecryptorsRejectUnknownVersion(t *testing.T) {
	config := Config{Key: bytes.Repeat([]byte{0x11}, 32)}
	header := bytes.Repeat([]byte{0xff}, headerSize)
	if data, err := DecryptBuffer(nil, header, config); data != nil || !errors.Is(err, errUnsupportedVersion) {
		t.Fatalf("buffer with an unknown version = %q, %v", data, err)
	}
	if data, err := DecryptBuffer(nil, header[:1], config); data != nil || !errors.Is(err, errUnexpectedEOF) {
		t.Fatalf("buffer with a truncated header = %q, %v", data, err)
	}
	var dst bytes.Buffer
	if n, err := Decrypt(&dst, bytes.NewReader(header), config); n != 0 || !errors.Is(err, errUnsupportedVersion) || dst.Len() != 0 {
		t.Fatalf("stream with an unknown version = %d, %v", n, err)
	}
	verifyVersionDetectingWriter(t, &dst, config, header)
}

func verifyVersionDetectingWriter(t *testing.T, dst *bytes.Buffer, config Config, header []byte) {
	t.Helper()
	w, err := DecryptWriter(dst, config)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := w.Write(nil); n != 0 || err != nil {
		t.Fatalf("empty ciphertext write = %d, %v", n, err)
	}
	if n, err := w.Write(header); n != 0 || !errors.Is(err, errUnsupportedVersion) || dst.Len() != 0 {
		t.Fatalf("writer with an unknown version = %d, %v", n, err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}
