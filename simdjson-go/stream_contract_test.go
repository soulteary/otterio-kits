package simdjson

import (
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"
)

type fragmentedNDJSON struct {
	io.Reader
	chunk int
}

func (r fragmentedNDJSON) Read(p []byte) (int, error) {
	return r.Reader.Read(p[:min(len(p), r.chunk)])
}

type ndjsonReadFailure struct{ err error }

func (r ndjsonReadFailure) Read([]byte) (int, error) { return 0, r.err }

func readNDStream(t *testing.T, reader io.Reader, reuse <-chan *ParsedJson) []Stream {
	t.Helper()
	output := make(chan Stream, 8)
	ParseNDStream(reader, output, reuse)
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	var results []Stream
	for {
		select {
		case result, ok := <-output:
			if !ok {
				return results
			}
			results = append(results, result)
		case <-timer.C:
			t.Fatal("NDJSON parser did not close its output channel")
		}
	}
}

func TestNDJSONStreamPreservesRecordOrderWithFragmentedReads(t *testing.T) {
	input := fragmentedNDJSON{Reader: strings.NewReader("{\"id\":1}\n{\"id\":2}\n[3,4]"), chunk: 5}
	reuse := make(chan *ParsedJson, 1)
	reuse <- &ParsedJson{Strings: &TStrings{}, Message: make([]byte, 0, (10<<20)+1024)}
	results := readNDStream(t, input, reuse)
	if !SupportedCPU() {
		requireSingleStreamError(t, results, nil)
		return
	}
	if len(results) < 2 || !errors.Is(results[len(results)-1].Error, io.EOF) {
		t.Fatalf("stream should end in io.EOF, got %+v", results)
	}
	var records []any
	for _, chunk := range results[:len(results)-1] {
		values := ndjsonRootValues(t, chunk)
		records = append(records, values...)
	}
	want := []any{map[string]any{"id": int64(1)}, map[string]any{"id": int64(2)}, []any{int64(3), int64(4)}}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("parsed records = %#v, want %#v", records, want)
	}
}

func ndjsonRootValues(t *testing.T, chunk Stream) []any {
	t.Helper()
	if chunk.Value == nil || chunk.Error != nil {
		t.Fatalf("unexpected NDJSON block: %+v", chunk)
	}
	it := chunk.Value.Iter()
	if got := it.Advance(); got != TypeRoot {
		t.Fatalf("first record type = %v, want root", got)
	}
	value, err := it.Interface()
	if err != nil {
		t.Fatal(err)
	}
	docs, ok := value.([]any)
	if !ok {
		t.Fatalf("root collection type = %T, want []any", value)
	}
	return docs
}

func TestNDJSONStreamReportsInputFailures(t *testing.T) {
	injected := errors.New("source interrupted")
	for _, tc := range []struct {
		name   string
		reader io.Reader
		want   error
	}{
		{"empty source", strings.NewReader(""), io.EOF},
		{"initial read fails", ndjsonReadFailure{injected}, injected},
		{"read to newline fails", io.MultiReader(strings.NewReader(`{"id":1}`), ndjsonReadFailure{injected}), injected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			results := readNDStream(t, tc.reader, nil)
			if !SupportedCPU() {
				requireSingleStreamError(t, results, nil)
			} else {
				requireSingleStreamError(t, results, tc.want)
			}
		})
	}
}

func requireSingleStreamError(t *testing.T, results []Stream, want error) {
	t.Helper()
	if len(results) != 1 || results[0].Value != nil || results[0].Error == nil {
		t.Fatalf("expected one stream error, got %+v", results)
	}
	if want != nil && !errors.Is(results[0].Error, want) {
		t.Fatalf("stream error = %v, want %v", results[0].Error, want)
	}
}
