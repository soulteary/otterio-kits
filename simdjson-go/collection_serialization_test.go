package simdjson

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestObjectElementsPreserveOrderAndReuseStorage(t *testing.T) {
	doc := ParsedJson{
		Message: []byte("firstlastend"),
		Strings: &TStrings{},
		Tape: []uint64{
			collectionTag(TagObjectStart) | 10,
			collectionTag(TagString), 5, collectionTag(TagInteger), 7,
			collectionTag(TagString) | 5, 4, collectionTag(TagString) | 9, 3,
			collectionTag(TagObjectEnd),
		},
	}
	load := func() *Object {
		t.Helper()
		it := doc.Iter()
		if got := it.Advance(); got != TypeObject {
			t.Fatalf("type = %v, want object", got)
		}
		object, err := it.Object(nil)
		if err != nil {
			t.Fatal(err)
		}
		return object
	}
	elements, err := load().Parse(nil)
	if err != nil || len(elements.Elements) != 2 || elements.Elements[0].Name != "first" || elements.Elements[1].Name != "last" {
		t.Fatalf("elements = %+v, %v", elements, err)
	}
	verifyParsedElements(t, elements)
	elements.Index["stale"] = 100
	reused, err := load().Parse(elements)
	if err != nil || reused != elements || reused.Lookup("stale") != nil {
		t.Fatalf("elements reused = %+v, %v", reused, err)
	}
	values, err := load().Map(map[string]any{"prior": true})
	if expected := map[string]any{"first": int64(7), "last": "end", "prior": true}; err != nil || !reflect.DeepEqual(values, expected) {
		t.Fatalf("object map = %v, %v", values, err)
	}
}

func verifyParsedElements(t *testing.T, elements *Elements) {
	t.Helper()
	last := elements.Lookup("last")
	if last == nil || last.Type != TypeString || elements.Lookup("Last") != nil {
		t.Fatalf("case-sensitive key lookup = %+v", last)
	}
	if got, err := last.Iter.String(); err != nil || got != "end" {
		t.Fatalf("last = %q, %v", got, err)
	}
	if got, err := elements.MarshalJSON(); err != nil || string(got) != `{"first":7,"last":"end"}` {
		t.Fatalf("elements JSON = %s, %v", got, err)
	}
}

func TestSerializerPreservesOverflowFlagsAndReusesDestination(t *testing.T) {
	flags := FloatOverflowedInteger.Flags()
	doc := ParsedJson{Strings: &TStrings{}, Tape: []uint64{
		collectionTag(TagArrayStart) | 5,
		collectionTag(TagFloat) | uint64(flags), math.Float64bits(1e22),
		collectionTag(TagBoolTrue), collectionTag(TagArrayEnd),
	}}
	for _, tc := range []struct {
		name string
		mode CompressMode
	}{{"none", CompressNone}, {"fast", CompressFast}, {"default", CompressDefault}, {"best", CompressBest}} {
		t.Run(tc.name, func(t *testing.T) {
			writer := NewSerializer()
			writer.CompressMode(tc.mode)
			reader := NewSerializer()
			const prefix = "frame:"
			wire := writer.Serialize([]byte(prefix), doc)
			if !strings.HasPrefix(string(wire), prefix) {
				t.Fatalf("serializer did not append to the buffer: %q", wire)
			}
			reuse := &ParsedJson{Tape: make([]uint64, 1, 12), Strings: &TStrings{B: []byte("old")}}
			for _, dst := range []*ParsedJson{nil, reuse} {
				parsed, err := reader.Deserialize(wire[len(prefix):], dst)
				if err != nil || (dst != nil && parsed != dst) {
					t.Fatalf("deserialize = %v, %v", parsed, err)
				}
				i := parsed.Iter()
				if typ := i.Advance(); typ != TypeArray {
					t.Fatalf("root type = %v", typ)
				}
				a, err := i.Array(nil)
				if err != nil {
					t.Fatal(err)
				}
				elem := a.Iter()
				if elem.PeekNext() != TypeFloat || elem.Advance() != TypeFloat || elem.PeekNext() != TypeBool {
					t.Fatal("iterator lost serialized array order")
				}
				value, gotFlags, err := elem.FloatFlags()
				if err != nil || value != 1e22 || !gotFlags.Contains(FloatOverflowedInteger) {
					t.Fatalf("float = %v with flags %v, %v", value, gotFlags, err)
				}
			}
		})
	}
}

func TestSerializerRejectsIncompleteFraming(t *testing.T) {
	s := NewSerializer()
	doc := ParsedJson{Strings: &TStrings{}, Tape: []uint64{collectionTag(TagNull)}}
	wire := s.Serialize(nil, doc)
	for _, tc := range []struct {
		name string
		wire []byte
	}{
		{"empty", nil},
		{"unsupported version", []byte{0xff}},
		{"missing length", wire[:1]},
		{"truncated body", wire[:len(wire)-1]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := s.Deserialize(tc.wire, nil); err == nil {
				t.Fatal("incomplete serialized document was accepted")
			}
		})
	}
}
