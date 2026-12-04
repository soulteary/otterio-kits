package simdjson

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func TestIteratorRejectsIncompleteValues(t *testing.T) {
	for _, spec := range []struct {
		name string
		tag  Tag
	}{
		{"float", TagFloat}, {"integer", TagInteger}, {"unsigned integer", TagUint}, {"string", TagString},
	} {
		t.Run(spec.name, func(t *testing.T) {
			doc := ParsedJson{Tape: []uint64{uint64(spec.tag) << JSONTAGOFFSET}}
			queued := doc.Iter()
			_ = queued.Advance()
			checkIncompleteScalar(t, queued)
		})
	}
}

func checkIncompleteScalar(t *testing.T, it Iter) {
	t.Helper()
	if _, err := it.Float(); err == nil {
		t.Error("incomplete scalar was converted to float")
	}
	if _, _, err := it.FloatFlags(); err == nil {
		t.Error("incomplete scalar yielded float flags")
	}
	if _, err := it.Int(); err == nil {
		t.Error("incomplete scalar was converted to int")
	}
	if _, err := it.Uint(); err == nil {
		t.Error("incomplete scalar was converted to uint")
	}
	if _, err := it.String(); err == nil {
		t.Error("incomplete scalar was converted to a string")
	}
	if _, err := it.MarshalJSON(); err == nil {
		t.Error("incomplete scalar was serialized")
	}
}

func TestIteratorRejectsInconsistentTagSpans(t *testing.T) {
	for _, tc := range []struct {
		name string
		tape []uint64
		want string
	}{
		{"zero-length skip", []uint64{uint64(TagNop) << JSONTAGOFFSET}, "invalid nop skip"},
		{"skip beyond tape", []uint64{uint64(TagNop)<<JSONTAGOFFSET | 4}, "offset bigger than tape"},
		{"array end before start", []uint64{uint64(TagArrayStart) << JSONTAGOFFSET}, "element has negative offset"},
		{"array end beyond tape", []uint64{uint64(TagArrayStart)<<JSONTAGOFFSET | 4}, "element extends beyond tape"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := ParsedJson{Tape: tc.tape}
			curr := p.Iter()
			var elem Iter
			if typ, err := curr.AdvanceIter(&elem); typ != TypeNone || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("advance = %v, %v; want error %q", typ, err, tc.want)
			}
		})
	}
}

func TestMarshalRejectsIncompleteContainersAndNonfiniteNumbers(t *testing.T) {
	tag := func(t Tag) uint64 { return uint64(t) << JSONTAGOFFSET }
	for _, tc := range []struct {
		name, message string
		tape          []uint64
		text          string
	}{
		{"unknown value", "no content queued", nil, ""},
		{"no object start", "end of object", []uint64{tag(TagObjectEnd)}, ""},
		{"no array start", "end of array", []uint64{tag(TagArrayEnd)}, ""},
		{"open array", "not closed", []uint64{tag(TagArrayStart) | 3, tag(TagNull)}, ""},
		{"object missing key", "expected key", []uint64{tag(TagObjectStart) | 4, tag(TagNull)}, ""},
		{"object missing value", "unexpected end of tape", []uint64{tag(TagObjectStart) | 4, tag(TagString), 1}, "k"},
		{"nonfinite number", "INF or NaN", []uint64{tag(TagFloat), math.Float64bits(math.Inf(1))}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := ParsedJson{Tape: tc.tape, Message: []byte(tc.text)}
			i := doc.Iter()
			if _, err := i.MarshalJSON(); err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("marshal = %v, want %q", err, tc.message)
			}
		})
	}
}

func TestObjectRejectsInvalidElementLayout(t *testing.T) {
	tag := func(t Tag) uint64 { return uint64(t) << JSONTAGOFFSET }
	for _, tc := range []struct {
		name, message string
		fields        []uint64
	}{
		{"missing value", "unexpected end of tape", []uint64{tag(TagString), 1}},
		{"invalid name offset", "outside valid area", []uint64{tag(TagString) | 2, 1, tag(TagNull)}},
		{"invalid name tag", "unexpected tag", []uint64{tag(TagInteger), 2, tag(TagNull)}},
		{"nested value extends past scope", "element extends beyond tape", []uint64{tag(TagString), 1, tag(TagArrayStart) | 7}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			obj := Object{tape: ParsedJson{Tape: tc.fields, Message: []byte("k")}}
			var value Iter
			if _, typ, err := obj.NextElementBytes(&value); typ != TypeNone || err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("object element = %v, %v; want %q", typ, err, tc.message)
			}
		})
	}
}

func TestArrayConversionsRejectIncompleteNumbers(t *testing.T) {
	for _, tag := range []Tag{TagFloat, TagInteger, TagUint} {
		t.Run(tag.String(), func(t *testing.T) {
			p := ParsedJson{Tape: []uint64{uint64(tag) << JSONTAGOFFSET}}
			asFloat := Array{tape: p}
			if values, err := asFloat.AsFloat(); values != nil || err == nil {
				t.Fatalf("float array = %v, %v", values, err)
			}
			asInteger := Array{tape: p}
			if values, err := asInteger.AsInteger(); values != nil || err == nil {
				t.Fatalf("int array = %v, %v", values, err)
			}
			asUnsigned := Array{tape: p}
			if values, err := asUnsigned.AsUint64(); values != nil || err == nil {
				t.Fatalf("uint array = %v, %v", values, err)
			}
		})
	}
}

func TestArrayFormatsRejectInvalidStringAndMissingEnd(t *testing.T) {
	badString := Array{tape: ParsedJson{Tape: []uint64{uint64(TagString)<<JSONTAGOFFSET | 5, 2, uint64(TagArrayEnd) << JSONTAGOFFSET}, Message: []byte("x")}}
	if values, err := badString.AsString(); values != nil || err == nil {
		t.Fatalf("invalid string array = %v, %v", values, err)
	}
	if values, err := badString.Interface(); values != nil || err == nil {
		t.Fatalf("invalid interface array = %v, %v", values, err)
	}
	if got, err := badString.MarshalJSON(); got != nil || err == nil {
		t.Fatalf("invalid serialized string array = %q, %v", got, err)
	}
	badEnd := Array{tape: ParsedJson{Tape: []uint64{uint64(TagNull) << JSONTAGOFFSET}}}
	if got, err := badEnd.MarshalJSON(); got != nil || err == nil || !strings.Contains(err.Error(), "expected TagArrayEnd") {
		t.Fatalf("missing final array tag = %q, %v", got, err)
	}
}

func TestParsedJSONResetClearsReusableStorage(t *testing.T) {
	doc := ParsedJson{
		Message: []byte("parsed"),
		Strings: &TStrings{B: []byte("copy")},
		Tape:    []uint64{uint64(TagNull) << JSONTAGOFFSET},
	}
	doc.Reset()
	if len(doc.Tape) != 0 || len(doc.Strings.B) != 0 || len(doc.Message) != 0 {
		t.Fatalf("reset left a record: %+v", doc)
	}
	if cap(doc.Tape) == 0 || cap(doc.Strings.B) == 0 || cap(doc.Message) == 0 {
		t.Fatalf("reset discarded storage: %+v", doc)
	}
}

func TestValueTypeNamesAreStable(t *testing.T) {
	for _, test := range []struct {
		kind Type
		name string
	}{
		{TypeNone, "(no type)"}, {TypeNull, "null"}, {TypeString, "string"},
		{TypeInt, "int"}, {TypeUint, "uint"}, {TypeFloat, "float"},
		{TypeBool, "bool"}, {TypeObject, "object"}, {TypeArray, "array"},
		{TypeRoot, "root"}, {Type(255), "(invalid)"},
	} {
		if got := test.kind.String(); got != test.name {
			t.Errorf("value type %d: got %q, want %q", test.kind, got, test.name)
		}
	}
}

func TestFindPathRejectsMissingAndNonObjectParents(t *testing.T) {
	// Object with one scalar field and one nested empty object.
	tag := func(t Tag) uint64 { return uint64(t) << JSONTAGOFFSET }
	p := ParsedJson{Tape: []uint64{
		tag(TagObjectStart) | 9,
		tag(TagString), 1, tag(TagNull),
		tag(TagString) | 1, 1, tag(TagObjectStart) | 8, tag(TagObjectEnd),
		tag(TagObjectEnd),
	}, Message: []byte("xy")}
	it := p.Iter()
	_ = it.Advance()
	o, err := it.Object(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range [][]string{nil, {"absent"}, {"y", "missing"}} {
		if _, err := o.FindPath(nil, path...); !errors.Is(err, ErrPathNotFound) {
			t.Errorf("FindPath(%v) = %v, want path-not-found", path, err)
		}
	}
	if _, err := o.FindPath(nil, "x", "child"); err == nil || !strings.Contains(err.Error(), "is not an object") {
		t.Fatalf("scalar parent accepted: %v", err)
	}
	dst := &Element{}
	if got, err := o.FindPath(dst, "x"); got != dst || err != nil || got.Type != TypeNull {
		t.Fatalf("valid lookup after failed searches = %+v, %v", got, err)
	}
}

func TestParserPropagatesRejectedOptions(t *testing.T) {
	refusal := errors.New("option was rejected")
	opt := ParserOption(func(*internalParsedJson) error { return refusal })
	for _, parse := range []func([]byte, *ParsedJson, ...ParserOption) (*ParsedJson, error){Parse, ParseND} {
		doc, err := parse([]byte(`{"a":1}`), nil, opt)
		if doc != nil || err == nil {
			t.Fatalf("parse with a rejected option = %v, %v", doc, err)
		}
		if SupportedCPU() && !errors.Is(err, refusal) {
			t.Fatalf("option rejection was lost: %v", err)
		}
	}
}
