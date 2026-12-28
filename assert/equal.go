package assert

import (
	"encoding/json"
	"math"
	"math/big"
	"reflect"
	"sync"

	"github.com/scenarigo/scenarigo/errors"
)

var (
	m        sync.RWMutex
	equalers []Equaler
)

// Equaler is the interface for custom equaler.
type Equaler interface {
	// Equal checks two values are equal or not.
	// If the ok is true, the err should be used as result.
	Equal(expected, got any) (ok bool, err error)
}

// RegisterCustomEqualer appends eq as a custom equaler.
// Registered equaler will be used when all default equalers judge two values are not equal.
func RegisterCustomEqualer(eq Equaler) {
	m.Lock()
	defer m.Unlock()
	equalers = append(equalers, eq)
}

// EqualerFunc is an adaptor to allow the use of ordinary functions as Equaler.
func EqualerFunc(eq func(any, any) (bool, error)) Equaler {
	return equaler(eq)
}

type equaler func(any, any) (bool, error)

// Equal implements Equaler interface.
func (eq equaler) Equal(expected, got any) (bool, error) {
	return eq(expected, got)
}

// Equal returns an assertion to ensure a value equals the expected value.
func Equal(expected any, customEqs ...Equaler) Assertion {
	return AssertionFunc(func(v any) error {
		if n, ok := v.(json.Number); ok {
			switch expected.(type) {
			case int, int8, int16, int32, int64,
				uint, uint8, uint16, uint32, uint64:
				i, err := n.Int64()
				if err == nil {
					v = i
				}
			case float32, float64:
				f, err := n.Float64()
				if err == nil {
					v = f
				}
			}
		}

		if reflect.DeepEqual(v, expected) {
			return nil
		}

		if isNil(v) && isNil(expected) {
			return nil
		}

		for _, eq := range customEqs {
			ok, err := eq.Equal(expected, v)
			if ok {
				return err
			}
		}

		m.RLock()
		defer m.RUnlock()
		for _, eq := range equalers {
			ok, err := eq.Equal(expected, v)
			if ok {
				return err
			}
		}

		if t := reflect.TypeOf(v); t != reflect.TypeOf(expected) {
			if t != nil && reflect.TypeOf(expected) != nil && isKindOfNumber(expected) && isKindOfNumber(v) {
				// Compare without narrowing or rounding either value to the other's type.
				x, y := numberAsBigFloat(expected), numberAsBigFloat(v)
				if x != nil && y != nil && x.Cmp(y) == 0 {
					return nil
				}
			} else {
				// try type conversion
				converted, err := convertToType(expected, t)
				if err == nil {
					if reflect.DeepEqual(v, converted) {
						return nil
					}
				}
			}
			return errors.Errorf("expected %T (%+v) but got %T (%+v)", expected, expected, v, v)
		} else if t.Kind() == reflect.String {
			return errors.Errorf("expected %q but got %q", expected, v)
		}
		return errors.Errorf("expected %+v but got %+v", expected, v)
	})
}

// numberAsBigFloat represents a supported numeric value exactly. NaN has no representation.
func numberAsBigFloat(v any) *big.Float {
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return new(big.Float).SetInt64(rv.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return new(big.Float).SetUint64(rv.Uint())
	case reflect.Float32, reflect.Float64:
		f := rv.Float()
		if math.IsNaN(f) {
			return nil
		}
		return new(big.Float).SetFloat64(f)
	}
	return nil
}

func isNil(i any) bool {
	defer func() {
		// return false if IsNil panics
		_ = recover()
	}()
	if i == nil {
		return true
	}
	return reflect.ValueOf(i).IsNil()
}
