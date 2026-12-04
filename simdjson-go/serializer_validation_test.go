package simdjson

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func serializerFrame(body []byte) []byte {
	frame := binary.AppendUvarint([]byte{serializedVersion}, uint64(len(body)))
	return append(frame, body...)
}

func serializerTestBlock(kind byte, payload []byte) []byte {
	if len(payload) == 0 && kind == blockTypeUncompressed {
		return []byte{0}
	}
	block := binary.AppendUvarint(nil, uint64(len(payload)+1))
	block = append(block, kind)
	return append(block, payload...)
}

func serializerTestTape(words byte, tags []byte, values []byte) []byte {
	body := []byte{words, 0, 0, 0, 0}
	body = binary.AppendUvarint(body, uint64(len(tags)))
	body = append(body, serializerTestBlock(blockTypeUncompressed, tags)...)
	body = binary.AppendUvarint(body, uint64(len(values)))
	body = append(body, serializerTestBlock(blockTypeUncompressed, values)...)
	return serializerFrame(body)
}

func TestDeserializeValidatesTapeShapeAndValues(t *testing.T) {
	tests := []struct {
		name string
		tape []byte
		want string
	}{
		{"tag without tape space", serializerTestTape(0, []byte{byte(TagNull)}, nil), "tags extended beyond tape"},
		{"unfilled tape", serializerTestTape(2, []byte{byte(TagNull)}, nil), "tags did not fill tape"},
		{"unused values", serializerTestTape(1, []byte{byte(TagNull)}, []byte{0}), "values did not fill tape"},
		{"unknown tag", serializerTestTape(1, []byte{'?'}, nil), "unknown tag"},
		{"array points outside tape", serializerTestTape(2, []byte{byte(TagArrayStart), byte(TagArrayEnd)}, binary.LittleEndian.AppendUint64(nil, 3)), "extends beyond tape"},
		{"root points outside tape", serializerTestTape(2, []byte{byte(TagRoot)}, binary.LittleEndian.AppendUint64(nil, 3)), "extends beyond tape"},
		{"mismatched structural end", serializerTestTape(2, []byte{byte(TagObjectStart), byte(TagArrayEnd)}, binary.LittleEndian.AppendUint64(nil, 2)), "start tag did not match"},
	}
	s := NewSerializer()
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			requireSerializerError(t, s, tc.tape, tc.want)
		})
	}
}

func TestDeserializeRejectsTagsWithoutRequiredValues(t *testing.T) {
	tests := []Tag{TagInteger, TagUint, TagFloat, TagString, TagArrayStart, TagObjectStart, TagRoot, tagFloatWithFlag}
	for _, tag := range tests {
		t.Run(tag.String(), func(t *testing.T) {
			requireSerializerError(t, NewSerializer(), serializerTestTape(3, []byte{byte(tag)}, nil), "no values left")
		})
	}
}

func TestDeserializeRejectsInvalidSectionLayout(t *testing.T) {
	for _, tc := range []struct {
		name string
		body []byte
		want string
	}{
		{"missing tape size", nil, "EOF"},
		{"missing string size", []byte{1}, "EOF"},
		{"missing string block size", []byte{1, 0}, "EOF"},
		{"empty string block for declared output", []byte{1, 1, 0}, "too small"},
		{"missing message size", []byte{1, 0, 0}, "EOF"},
		{"missing message block size", []byte{1, 0, 0, 0}, "EOF"},
		{"missing tag size", []byte{1, 0, 0, 0, 0}, "EOF"},
		{"missing tag block size", []byte{1, 0, 0, 0, 0, 1}, "decompressing tags"},
		{"missing value size", []byte{1, 0, 0, 0, 0, 0, 0}, "EOF"},
		{"value block outside input", []byte{1, 0, 0, 0, 0, 0, 0, 1, 4}, "decompressing values"},
		{"unknown string encoding", []byte{1, 1, 1, 9}, "unknown compression type"},
		{"short uncompressed string", []byte{1, 2, 2, blockTypeUncompressed, 'a'}, "short uncompressed block"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requireSerializerError(t, NewSerializer(), serializerFrame(tc.body), tc.want)
		})
	}
}

func TestDeserializeRejectsInvalidCompressedSections(t *testing.T) {
	encoder, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = encoder.Close() }()
	encodedNull := encoder.EncodeAll([]byte{byte(TagNull)}, nil)
	for _, tc := range []struct {
		name string
		body []byte
		want string
	}{
		{"invalid S2 tags", appendTagValueSections(blockTypeS2, []byte("broken"), 1, blockTypeUncompressed, nil, 0), "decompressing tags"},
		{"invalid S2 values", appendTagValueSections(blockTypeUncompressed, []byte{byte(TagInteger)}, 1, blockTypeS2, []byte("broken"), 8), "decompressing values"},
		{"wrong Zstandard output length", appendTagValueSections(blockTypeZstd, encodedNull, 2, blockTypeUncompressed, nil, 0), "zstd decompressed size mismatch"},
		{"invalid S2 strings", append([]byte{1, 1}, append(serializerTestBlock(blockTypeS2, []byte("broken")), []byte{0, 0, 1, 2, blockTypeUncompressed, byte(TagNull), 0, 0}...)...), "reading strings"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requireSerializerError(t, NewSerializer(), serializerFrame(tc.body), tc.want)
		})
	}
}

func appendTagValueSections(tagEncoding byte, tags []byte, tagCount byte, valueEncoding byte, values []byte, valueCount byte) []byte {
	body := []byte{1, 0, 0, 0, 0, tagCount}
	body = append(body, serializerTestBlock(tagEncoding, tags)...)
	body = append(body, valueCount)
	return append(body, serializerTestBlock(valueEncoding, values)...)
}

func requireSerializerError(t *testing.T, s *Serializer, frame []byte, want string) {
	t.Helper()
	if _, err := s.Deserialize(frame, nil); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("decode error = %v, want %q", err, want)
	}
}
