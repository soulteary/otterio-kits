package simdjson

import (
	"errors"
	"math"
	"reflect"
	"testing"
)

func TestIteratorScalarMutationsRoundTrip(t *testing.T) {
	value := fixtureScalarIterator(t, TagInteger, 19, TypeInt)
	if err := value.SetFloat(-3.75); err != nil {
		t.Fatal(err)
	}
	got, flags, err := value.FloatFlags()
	if got != -3.75 || flags != 0 || err != nil {
		t.Fatalf("float = %v, flags %v, %v", got, flags, err)
	}
	if got, err := value.Int(); got != -3 || err != nil {
		t.Fatalf("int conversion = %v, %v", got, err)
	}
	if _, err := value.Uint(); err == nil {
		t.Fatal("negative float converted to uint")
	}
	if err := value.SetInt(-99); err != nil {
		t.Fatal(err)
	}
	if got, err := value.Float(); err != nil || got != -99 {
		t.Fatalf("int to float = %v, %v", got, err)
	}
	if _, err := value.Uint(); err == nil {
		t.Fatal("negative integer converted to uint")
	}
}

func TestIteratorUnsignedMutationsRoundTrip(t *testing.T) {
	value := fixtureScalarIterator(t, TagInteger, 19, TypeInt)
	if err := value.SetUInt(math.MaxUint64); err != nil {
		t.Fatal(err)
	}
	if got, err := value.Uint(); err != nil || got != math.MaxUint64 {
		t.Fatalf("uint = %v, %v", got, err)
	}
	if got, flags, err := value.FloatFlags(); got != float64(math.MaxUint64) || flags != 0 || err != nil {
		t.Fatalf("uint to float = %v, flags %v, %v", got, flags, err)
	}
	if _, err := value.Int(); err == nil {
		t.Fatal("max uint64 converted to int64")
	}
}

func TestIteratorStringMutationsRoundTrip(t *testing.T) {
	value := fixtureScalarIterator(t, TagInteger, 19, TypeInt)
	if err := value.SetString("a \"quote\""); err != nil {
		t.Fatal(err)
	}
	if got, err := value.StringBytes(); err != nil || string(got) != "a \"quote\"" {
		t.Fatalf("string bytes = %q, %v", got, err)
	}
	if got, err := value.MarshalJSON(); err != nil || string(got) != `"a \"quote\""` {
		t.Fatalf("serialized string = %q, %v", got, err)
	}
	if err := value.SetBool(false); err == nil {
		t.Fatal("string changed to a boolean")
	}

	if err := value.SetNull(); err != nil || value.Type() != TypeNull {
		t.Fatalf("reset string to null = %v, %v", value.Type(), err)
	}
	if _, err := value.StringBytes(); err == nil {
		t.Fatal("null read as a string")
	}
}

func TestIteratorBooleanChangesRoundTrip(t *testing.T) {
	array := testArray(collectionTag(TagNull))
	boolean := array.Iter()
	if typ := boolean.Advance(); typ != TypeNull {
		t.Fatalf("initial type = %v, want null", typ)
	}
	for _, want := range []bool{true, false} {
		if err := boolean.SetBool(want); err != nil {
			t.Fatal(err)
		}
		if got, err := boolean.Bool(); err != nil || got != want {
			t.Fatalf("bool = %v, %v; want %v", got, err, want)
		}
		for name, mutate := range map[string]func() error{
			"float": func() error { return boolean.SetFloat(2) },
			"int":   func() error { return boolean.SetInt(2) },
			"uint":  func() error { return boolean.SetUInt(2) },
			"text":  func() error { return boolean.SetString("no") },
		} {
			if err := mutate(); err == nil {
				t.Errorf("boolean changed to %s", name)
			}
		}
	}
	if err := boolean.SetNull(); err != nil || boolean.Type() != TypeNull {
		t.Fatalf("reset boolean to null = %v, %v", boolean.Type(), err)
	}
	if _, err := boolean.Bool(); err == nil {
		t.Fatal("null read as a boolean")
	}
}

func fixtureScalarIterator(t *testing.T, tag Tag, n uint64, typ Type) *Iter {
	t.Helper()
	array := testArray(collectionTag(tag), n)
	array.tape.Strings = &TStrings{}
	source := array.Iter()
	var value Iter
	if got, err := source.AdvanceIter(&value); got != typ || err != nil {
		t.Fatalf("scalar type = %v, %v; want %v", got, err, typ)
	}
	return &value
}

func TestIteratorFloatConversionRejectsOverflow(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value float64
	}{
		{"integer overflow", 1e21},
		{"integer underflow", -1e21},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testArray(collectionTag(TagFloat), math.Float64bits(tc.value))
			it := p.Iter()
			_ = it.Advance()
			if _, err := it.Int(); err == nil {
				t.Fatal("out-of-range float converted to int")
			}
			if _, err := it.Uint(); err == nil {
				t.Fatal("out-of-range float converted to uint")
			}
		})
	}
}

func TestParsedJSONCloneDoesNotShareRecordStorage(t *testing.T) {
	p := ParsedJson{
		Message: []byte("one"),
		Strings: &TStrings{B: []byte("two")},
		Tape: []uint64{
			collectionTag(TagRoot) | 4, collectionTag(TagString), 3, collectionTag(TagRoot),
			collectionTag(TagRoot) | 8, collectionTag(TagString) | STRINGBUFBIT, 3, collectionTag(TagRoot) | 4,
		},
	}
	clone := p.Clone(nil)
	reuse := p.Clone(&ParsedJson{Tape: make([]uint64, 0, 1), Strings: &TStrings{}})
	p.Message[0] = 'x'
	p.Strings.B[0] = 'x'
	p.Tape[0] = collectionTag(TagNull)
	for _, record := range []*ParsedJson{clone, reuse} {
		var records []string
		if err := record.ForEach(func(i Iter) error {
			value, err := i.String()
			records = append(records, value)
			return err
		}); err != nil || !reflect.DeepEqual(records, []string{"one", "two"}) {
			t.Fatalf("records = %q, %v", records, err)
		}
	}
	stop := errors.New("stop after one record")
	calls := 0
	if err := clone.ForEach(func(Iter) error {
		calls++
		return stop
	}); !errors.Is(err, stop) || calls != 1 {
		t.Fatalf("stopping record iteration made %d calls and returned %v", calls, err)
	}
}
