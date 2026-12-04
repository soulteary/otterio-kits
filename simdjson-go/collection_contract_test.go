package simdjson

import (
	"math"
	"reflect"
	"testing"
)

func collectionTag(tag Tag) uint64 { return uint64(tag) << JSONTAGOFFSET }

func testArray(tape ...uint64) Array {
	return Array{tape: ParsedJson{Tape: append(tape, collectionTag(TagArrayEnd))}}
}

func TestArrayNumericConversions(t *testing.T) {
	a := testArray(collectionTag(TagInteger), ^uint64(2), collectionTag(TagFloat), math.Float64bits(2.75), collectionTag(TagUint), math.MaxUint64)
	if got, err := a.AsFloat(); err != nil || !reflect.DeepEqual(got, []float64{-3, 2.75, float64(math.MaxUint64)}) {
		t.Fatalf("floats = %v, %v", got, err)
	}

	a = testArray(collectionTag(TagFloat), math.Float64bits(-2.75), collectionTag(TagInteger), 9)
	if got, err := a.AsInteger(); err != nil || !reflect.DeepEqual(got, []int64{-2, 9}) {
		t.Fatalf("integers = %v, %v", got, err)
	}

	a = testArray(collectionTag(TagInteger), 5, collectionTag(TagFloat), math.Float64bits(8.9), collectionTag(TagUint), math.MaxUint64)
	if got, err := a.AsUint64(); err != nil || !reflect.DeepEqual(got, []uint64{5, 8, math.MaxUint64}) {
		t.Fatalf("unsigned integers = %v, %v", got, err)
	}
}

func TestArrayRejectsNumericConversionOutsideRange(t *testing.T) {
	for _, tc := range []struct {
		name       string
		tag        Tag
		value      uint64
		asUnsigned bool
	}{
		{"signed overflow", TagFloat, math.Float64bits(1e20), false},
		{"signed underflow", TagFloat, math.Float64bits(-1e20), false},
		{"unsigned overflow", TagFloat, math.Float64bits(1e20), true},
		{"negative float", TagFloat, math.Float64bits(-0.75), true},
		{"negative integer", TagInteger, math.MaxUint64, true},
		{"unsigned into signed", TagUint, math.MaxUint64, false},
		{"nonnumeric into signed", TagNull, 0, false},
		{"nonnumeric into unsigned", TagNull, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testArray(collectionTag(tc.tag), tc.value)
			if tc.asUnsigned {
				if got, err := a.AsUint64(); err == nil || got != nil {
					t.Fatalf("unsigned conversion accepted invalid value (%v, %v)", got, err)
				}
			} else if got, err := a.AsInteger(); err == nil || got != nil {
				t.Fatalf("signed conversion accepted invalid value (%v, %v)", got, err)
			}
		})
	}
	a := testArray(collectionTag(TagBoolTrue))
	if got, err := a.AsFloat(); err == nil || got != nil {
		t.Fatalf("float conversion accepted boolean (%v, %v)", got, err)
	}
}

func TestArrayStringConversionAndMarshaling(t *testing.T) {
	a := testArray(collectionTag(TagString), 3, collectionTag(TagString)|3, 3)
	a.tape.Message = []byte("onetwo")
	if got, err := a.AsString(); err != nil || !reflect.DeepEqual(got, []string{"one", "two"}) {
		t.Fatalf("strings = %v, %v", got, err)
	}
	mixed := testArray(collectionTag(TagString), 3, collectionTag(TagInteger), 7, collectionTag(TagFloat), math.Float64bits(1.25), collectionTag(TagBoolTrue), collectionTag(TagBoolFalse), collectionTag(TagNull))
	mixed.tape.Message = []byte("one")
	if got, err := mixed.AsString(); err == nil || got != nil {
		t.Fatalf("mixed array read without conversion = %v, %v", got, err)
	}
	if got, err := mixed.AsStringCvt(); err != nil || !reflect.DeepEqual(got, []string{"one", "7", "1.25", "true", "false", "null"}) {
		t.Fatalf("converted strings = %v, %v", got, err)
	}
	if got, err := mixed.MarshalJSONBuffer([]byte("prefix:")); err != nil || string(got) != `prefix:["one",7,1.25,true,false,null]` {
		t.Fatalf("mixed JSON = %q, %v", got, err)
	}
	if got, err := mixed.Interface(); err != nil || !reflect.DeepEqual(got, []any{"one", int64(7), 1.25, true, false, nil}) {
		t.Fatalf("mixed interface = %v, %v", got, err)
	}
	nested := testArray(collectionTag(TagObjectStart)|2, collectionTag(TagObjectEnd))
	if got, err := nested.AsStringCvt(); err == nil || got != nil {
		t.Fatalf("nested value accepted as scalar = %v, %v", got, err)
	}
}

func TestArrayFilterRemovesTailWithoutReordering(t *testing.T) {
	a := testArray(collectionTag(TagInteger), 2, collectionTag(TagInteger), 5, collectionTag(TagInteger), 8)
	if got := a.FirstType(); got != TypeInt {
		t.Fatalf("first type = %v, want integer", got)
	}
	var seen []int64
	a.ForEach(func(i Iter) {
		v, err := i.Int()
		if err != nil {
			t.Fatal(err)
		}
		seen = append(seen, v)
	})
	if !reflect.DeepEqual(seen, []int64{2, 5, 8}) {
		t.Fatalf("visited elements = %v, want [2 5 8]", seen)
	}
	a.DeleteElems(func(i Iter) bool {
		v, err := i.Int()
		if err != nil {
			t.Fatal(err)
		}
		return v == 8
	})
	if raw, err := a.MarshalJSON(); err != nil || string(raw) != "[2,5]" {
		t.Fatalf("remaining JSON = %q, %v", raw, err)
	}
}
