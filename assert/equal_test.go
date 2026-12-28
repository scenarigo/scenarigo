package assert

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/scenarigo/scenarigo/errors"
)

func TestEqual(t *testing.T) {
	s := "string"
	type myString string
	tests := map[string]struct {
		expected  any
		customEqs []Equaler
		ok        any
		ng        any
	}{
		"nil": {
			expected: nil,
			ok:       nil,
			ng:       &s,
		},
		"nil (got typed nil)": {
			expected: nil,
			ok:       (*string)(nil),
			ng:       &s,
		},
		"nil (expect typed nil)": {
			expected: (*string)(nil),
			ok:       nil,
			ng:       &s,
		},
		"integer": {
			expected: 1,
			ok:       1,
			ng:       2,
		},
		"integer (type conversion)": {
			expected: 1,
			ok:       uint64(1),
			ng:       uint64(2),
		},
		"string": {
			expected: "test",
			ok:       "test",
			ng:       "develop",
		},
		"string (type conversion)": {
			expected: "test",
			ok:       myString("test"),
			ng:       myString("develop"),
		},
		"custom equalers": {
			expected: "test",
			customEqs: []Equaler{
				EqualerFunc(func(x, y any) (bool, error) {
					return false, nil
				}),
				EqualerFunc(func(x, y any) (bool, error) {
					s, ok := y.(string)
					if !ok {
						return false, nil
					}
					return s == "dev", nil
				}),
			},
			ok: "dev",
			ng: "prod",
		},
		"json.Number (string)": {
			expected: "100",
			ok:       json.Number("100"),
			ng:       json.Number("0.01"),
		},
		"json.Number (int)": {
			expected: 100,
			ok:       json.Number("100"),
			ng:       json.Number("0.01"),
		},
		"json.Number (float)": {
			expected: 0.01,
			ok:       json.Number("0.01"),
			ng:       json.Number("100"),
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assertion := Equal(tc.expected, tc.customEqs...)
			if err := assertion.Assert(tc.ok); err != nil {
				t.Errorf("unexpected error: %s", err)
			}
			if err := assertion.Assert(tc.ng); err == nil {
				t.Errorf("expected error but no error")
			}
		})
	}
}

func TestEqualMixedNumeric(t *testing.T) {
	type signed int64
	type unsigned uint64
	type text string

	tests := []struct {
		name  string
		a, b  any
		equal bool
	}{
		{"zero", int(0), uint8(0), true},
		{"positive", int8(42), uint64(42), true},
		{"negative", int8(-1), int64(-1), true},
		{"named integers", signed(42), unsigned(42), true},
		{"int and exact float", int64(42), float64(42), true},
		{"exact large float", int64(1 << 53), float64(1 << 53), true},
		{"overflow to zero", int64(256), uint8(0), false},
		{"far overflow to zero", int64(1 << 40), uint32(0), false},
		{"negative and max unsigned", int64(-1), ^uint64(0), false},
		{"fractional float", float64(1.5), int64(1), false},
		{"different float precision", float64(0.1), float32(0.1), false},
		{"integer beyond float precision", int64(1<<53 + 1), float64(1 << 53), false},
		{"max unsigned and rounded float", ^uint64(0), float64(1 << 64), false},
		{"same infinity", float32(math.Inf(1)), math.Inf(1), true},
		{"opposite infinity", float32(math.Inf(1)), math.Inf(-1), false},
		{"nan", float32(math.NaN()), math.NaN(), false},
		{"different integers", int16(0), uint8(1), false},
		{"number and bool", int(0), false, false},
		{"different bools", false, true, false},
		{"different strings", "", "x", false},
		{"named string conversion", "x", text("x"), true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, pair := range []struct {
				expected, got any
			}{{tc.a, tc.b}, {tc.b, tc.a}} {
				err := Equal(pair.expected).Assert(pair.got)
				if (err == nil) != tc.equal {
					t.Errorf("Equal(%T(%v)).Assert(%T(%v)) = %v; want equal %t", pair.expected, pair.expected, pair.got, pair.got, err, tc.equal)
				}
			}
		})
	}
}

func TestEqualMixedNumericJSONNumber(t *testing.T) {
	tests := []struct {
		expected any
		got      json.Number
		equal    bool
	}{
		{uint16(256), json.Number("256"), true},
		{int32(256), json.Number("0"), false},
		{float64(1.5), json.Number("1.5"), true},
	}
	for _, tc := range tests {
		if err := Equal(tc.expected).Assert(tc.got); (err == nil) != tc.equal {
			t.Errorf("Equal(%v).Assert(%q) = %v; want equal %t", tc.expected, tc.got, err, tc.equal)
		}
	}
}

func TestEqualMixedNumericBuild(t *testing.T) {
	expected := yaml.MapSlice{
		{Key: "count", Value: int64(256)},
		{Key: "zero", Value: int(0)},
	}
	assertion, err := Build(t.Context(), expected)
	if err != nil {
		t.Fatal(err)
	}
	if err := assertion.Assert(map[string]any{"count": uint16(256), "zero": uint8(0)}); err != nil {
		t.Fatalf("equal fields: %v", err)
	}
	if err := assertion.Assert(map[string]any{"count": uint8(0), "zero": uint8(0)}); err == nil {
		t.Fatal("expected unequal count to fail")
	}
}

func TestEqual_NilActual(t *testing.T) {
	// Asserting a non-nil expected value against a nil actual value must
	// return an error instead of panicking with
	// "reflect: nil type passed to Type.ConvertibleTo".
	tests := map[string]struct {
		expected any
	}{
		"string":  {expected: "value"},
		"int":     {expected: 1},
		"struct":  {expected: struct{ A int }{A: 1}},
		"pointer": {expected: func() *string { s := "v"; return &s }()},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("unexpected panic: %v", r)
				}
			}()
			if err := Equal(tc.expected).Assert(nil); err == nil {
				t.Fatal("expected error but no error")
			}
		})
	}
}

func TestCustomEqualer(t *testing.T) {
	RegisterCustomEqualer(EqualerFunc(func(a, b any) (bool, error) {
		v, ok := a.(int)
		if !ok {
			return false, nil
		}
		if v == 100 {
			// 1 always succeeds
			return true, nil
		}
		return true, errors.New("custom equaler 1")
	}))
	RegisterCustomEqualer(EqualerFunc(func(a, b any) (bool, error) {
		v, ok := a.(bool)
		if !ok {
			return false, nil
		}
		if v {
			// true always succeeds
			return true, nil
		}
		return true, errors.New("custom equaler 2")
	}))
	defer func() {
		m.Lock()
		defer m.Unlock()
		equalers = nil
	}()

	tests := map[string]struct {
		expected any
		got      any
		error    error
	}{
		"equal": {
			expected: 0,
			got:      0,
			error:    nil,
		},
		"not equal but passed by first custom equaler": {
			expected: 100,
			got:      0,
			error:    nil,
		},
		"not equal (first equaler returns error)": {
			expected: 0,
			got:      100,
			error:    errors.New("custom equaler 1"),
		},
		"not equal (second equaler returns error)": {
			expected: false,
			got:      true,
			error:    errors.New("custom equaler 2"),
		},
		"not equal (through all custom equalers)": {
			expected: "100",
			got:      0,
			error:    errors.New("expected string (100) but got int (0)"),
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			gotError := Equal(test.expected).Assert(test.got)
			if gotError == nil {
				if test.error != nil {
					t.Errorf("expect %q but got nil", test.error)
				}
			} else {
				if test.error == nil {
					t.Errorf("expect nil but got %q", gotError)
				} else if gotError.Error() != test.error.Error() {
					t.Errorf("expect %q but got %q", test.error, gotError)
				}
			}
		})
	}
}

func TestConvert(t *testing.T) {
	tests := []struct {
		expected any
		got      any
		ok       bool
	}{
		{
			expected: 5,
			got:      uint64(5),
			ok:       true,
		},
		{
			expected: "test",
			got:      5,
			ok:       false,
		},
	}
	for i, test := range tests {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			_, err := convert(test.expected, test.got)
			if test.ok && err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if !test.ok && err == nil {
				t.Fatal("expected error but no error")
			}
		})
	}
	t.Run("convertToType with nil target type", func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("unexpected panic: %v", r)
			}
		}()
		if _, err := convertToType("v", reflect.Type(nil)); err == nil {
			t.Fatal("expected error but no error")
		}
	})
	t.Run("convertToBigInt", func(t *testing.T) {
		if _, err := convertToBigInt("bad value"); err == nil {
			t.Fatal("expected error but not eror")
		}
	})
	t.Run("convertToBigFloat", func(t *testing.T) {
		if _, err := convertToBigFloat("bad value"); err == nil {
			t.Fatal("expected error but not eror")
		}
	})
	t.Run("convertToInt64", func(t *testing.T) {
		if _, err := convertToInt64("bad value"); err == nil {
			t.Fatal("expected error but not eror")
		}
	})
	t.Run("convertToUint64", func(t *testing.T) {
		if _, err := convertToUint64("bad value"); err == nil {
			t.Fatal("expected error but not eror")
		}
	})
	t.Run("convertToFloat64", func(t *testing.T) {
		if _, err := convertToFloat64("bad value"); err == nil {
			t.Fatal("expected error but not eror")
		}
	})
}

func TestIsNil(t *testing.T) {
	s := "string"
	tests := map[string]struct {
		v      any
		expect bool
	}{
		"nil": {
			v:      nil,
			expect: true,
		},
		"nil (string pointer)": {
			v:      (*string)(nil),
			expect: true,
		},
		"not nil (string pointer)": {
			v:      &s,
			expect: false,
		},
		"not nullable (reflect.Value.IsNil() panics)": {
			v:      s,
			expect: false,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if got, expect := isNil(test.v), test.expect; got != expect {
				t.Fatalf("expect %t but got %t", expect, got)
			}
		})
	}
}
