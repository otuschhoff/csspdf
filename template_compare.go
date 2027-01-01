package csspdf

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	htmltmpl "html/template"
	"math"
	"reflect"
	"strconv"
)

//nolint:gochecknoglobals // read-only stateless comparison function map shared when no custom FuncMap factory is configured
var staticCompareFuncMap = htmltmpl.FuncMap{
	"eq": templateEqual,
	"ne": templateNotEqual,
	"lt": templateLess,
	"le": templateLessOrEqual,
	"gt": templateGreater,
	"ge": templateGreaterOrEqual,
}

func compareTemplateFuncs() htmltmpl.FuncMap {
	return htmltmpl.FuncMap{
		"eq": templateEqual,
		"ne": templateNotEqual,
		"lt": templateLess,
		"le": templateLessOrEqual,
		"gt": templateGreater,
		"ge": templateGreaterOrEqual,
	}
}

func templateEqual(arg1 any, arg2 ...any) (bool, error) {
	if len(arg2) == 0 {
		return false, errors.New("missing argument for comparison")
	}
	for _, candidate := range arg2 {
		equal, err := valuesEqual(arg1, candidate)
		if err != nil {
			return false, err
		}
		if equal {
			return true, nil
		}
	}
	return false, nil
}

func templateNotEqual(arg1, arg2 any) (bool, error) {
	equal, err := valuesEqual(arg1, arg2)
	if err != nil {
		return false, err
	}
	return !equal, nil
}

func templateLess(arg1, arg2 any) (bool, error) {
	order, ordered, err := compareOrdered(arg1, arg2)
	if err != nil || !ordered {
		return false, err
	}
	return order < 0, nil
}

func templateLessOrEqual(arg1, arg2 any) (bool, error) {
	order, ordered, err := compareOrdered(arg1, arg2)
	if err != nil || !ordered {
		return false, err
	}
	return order <= 0, nil
}

func templateGreater(arg1, arg2 any) (bool, error) {
	order, ordered, err := compareOrdered(arg1, arg2)
	if err != nil || !ordered {
		return false, err
	}
	return order > 0, nil
}

func templateGreaterOrEqual(arg1, arg2 any) (bool, error) {
	order, ordered, err := compareOrdered(arg1, arg2)
	if err != nil || !ordered {
		return false, err
	}
	return order >= 0, nil
}

func valuesEqual(left, right any) (bool, error) {
	if left == nil || right == nil {
		return left == right, nil
	}
	if order, ordered, ok, err := compareNumbers(left, right); ok || err != nil {
		return ordered && order == 0, err
	}
	lv, rv := reflect.ValueOf(left), reflect.ValueOf(right)
	if lv.Kind() == reflect.String && rv.Kind() == reflect.String {
		return lv.String() == rv.String(), nil
	}
	if lv.Kind() == reflect.Bool && rv.Kind() == reflect.Bool {
		return lv.Bool() == rv.Bool(), nil
	}
	if lv.Type().Comparable() && rv.Type().Comparable() && lv.Type() == rv.Type() {
		return left == right, nil
	}
	return false, fmt.Errorf("incompatible types for comparison: %T and %T", left, right)
}

// compareOrdered returns (order, ordered, err). When either operand is IEEE 754
// NaN, ordered is false so all relational operators (<, <=, >, >=, ==) yield
// false per IEEE 754 and Go's text/template contract.
func compareOrdered(left, right any) (int, bool, error) {
	if order, ordered, ok, err := compareNumbers(left, right); ok || err != nil {
		return order, ordered, err
	}
	lv, rv := reflect.ValueOf(left), reflect.ValueOf(right)
	if lv.IsValid() && rv.IsValid() && lv.Kind() == reflect.String && rv.Kind() == reflect.String {
		return cmp.Compare(lv.String(), rv.String()), true, nil
	}
	return 0, false, fmt.Errorf("incompatible types for comparison: %T and %T", left, right)
}

type parsedNumber struct {
	intVal   int64
	uintVal  uint64
	floatVal float64
	isInt    bool
	isUint   bool
}

func compareNumbers(left, right any) (int, bool, bool, error) {
	ln, lok, lerr := parseTemplateNumber(left)
	if lerr != nil {
		return 0, false, false, lerr
	}
	rn, rok, rerr := parseTemplateNumber(right)
	if rerr != nil {
		return 0, false, false, rerr
	}
	if !lok || !rok {
		return 0, false, false, nil
	}
	order, ordered := compareParsedNumbers(ln, rn)
	return order, ordered, true, nil
}

func compareParsedNumbers(ln, rn parsedNumber) (int, bool) {
	switch {
	case ln.isInt && rn.isInt:
		return cmp.Compare(ln.intVal, rn.intVal), true
	case ln.isUint && rn.isUint:
		return cmp.Compare(ln.uintVal, rn.uintVal), true
	case ln.isInt && rn.isUint:
		if ln.intVal < 0 {
			return -1, true
		}
		return cmp.Compare(uint64(ln.intVal), rn.uintVal), true
	case ln.isUint && rn.isInt:
		if rn.intVal < 0 {
			return 1, true
		}
		return cmp.Compare(ln.uintVal, uint64(rn.intVal)), true
	default:
		if math.IsNaN(ln.floatVal) || math.IsNaN(rn.floatVal) {
			return 0, false
		}
		return cmp.Compare(ln.floatVal, rn.floatVal), true
	}
}

func parseTemplateNumber(value any) (parsedNumber, bool, error) {
	if num, ok := value.(json.Number); ok {
		return parseJSONNumber(num)
	}
	rv := reflect.ValueOf(value)
	if !rv.IsValid() {
		return parsedNumber{}, false, nil
	}
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v := rv.Int()
		return parsedNumber{intVal: v, floatVal: float64(v), isInt: true}, true, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		v := rv.Uint()
		return parsedNumber{uintVal: v, floatVal: float64(v), isUint: true}, true, nil
	case reflect.Float32, reflect.Float64:
		return parsedNumber{floatVal: rv.Float()}, true, nil
	case reflect.Invalid, reflect.Bool, reflect.Complex64, reflect.Complex128,
		reflect.Array, reflect.Chan, reflect.Func, reflect.Interface,
		reflect.Map, reflect.Pointer, reflect.Slice, reflect.String,
		reflect.Struct, reflect.UnsafePointer:
		return parsedNumber{}, false, nil
	default:
		return parsedNumber{}, false, nil
	}
}

func parseJSONNumber(num json.Number) (parsedNumber, bool, error) {
	if i, err := num.Int64(); err == nil {
		return parsedNumber{intVal: i, floatVal: float64(i), isInt: true}, true, nil
	}
	if u, err := strconv.ParseUint(num.String(), 10, 64); err == nil {
		return parsedNumber{uintVal: u, floatVal: float64(u), isUint: true}, true, nil
	}
	f, err := num.Float64()
	if err != nil {
		return parsedNumber{}, false, fmt.Errorf("invalid json.Number %q: %w", num.String(), err)
	}
	return parsedNumber{floatVal: f}, true, nil
}
