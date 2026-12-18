package csspdf

import (
	"encoding/json"
	"errors"
	"fmt"
	htmltmpl "html/template"
	"reflect"
)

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
	cmp, err := compareOrdered(arg1, arg2)
	if err != nil {
		return false, err
	}
	return cmp < 0, nil
}

func templateLessOrEqual(arg1, arg2 any) (bool, error) {
	cmp, err := compareOrdered(arg1, arg2)
	if err != nil {
		return false, err
	}
	return cmp <= 0, nil
}

func templateGreater(arg1, arg2 any) (bool, error) {
	cmp, err := compareOrdered(arg1, arg2)
	if err != nil {
		return false, err
	}
	return cmp > 0, nil
}

func templateGreaterOrEqual(arg1, arg2 any) (bool, error) {
	cmp, err := compareOrdered(arg1, arg2)
	if err != nil {
		return false, err
	}
	return cmp >= 0, nil
}

func valuesEqual(left, right any) (bool, error) {
	if left == nil || right == nil {
		return left == right, nil
	}
	if cmp, ok, err := compareNumbers(left, right); ok || err != nil {
		return cmp == 0, err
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

func compareOrdered(left, right any) (int, error) {
	if cmp, ok, err := compareNumbers(left, right); ok || err != nil {
		return cmp, err
	}
	lv, rv := reflect.ValueOf(left), reflect.ValueOf(right)
	if lv.IsValid() && rv.IsValid() && lv.Kind() == reflect.String && rv.Kind() == reflect.String {
		return compareStrings(lv.String(), rv.String()), nil
	}
	return 0, fmt.Errorf("incompatible types for comparison: %T and %T", left, right)
}

func compareStrings(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

type parsedNumber struct {
	intVal   int64
	floatVal float64
	isInt    bool
}

func compareNumbers(left, right any) (int, bool, error) {
	ln, lok, lerr := parseTemplateNumber(left)
	if lerr != nil {
		return 0, false, lerr
	}
	rn, rok, rerr := parseTemplateNumber(right)
	if rerr != nil {
		return 0, false, rerr
	}
	if !lok || !rok {
		return 0, false, nil
	}
	if ln.isInt && rn.isInt {
		return compareInt64(ln.intVal, rn.intVal), true, nil
	}
	return compareFloat64(ln.floatVal, rn.floatVal), true, nil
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
		return parsedNumber{floatVal: float64(v)}, true, nil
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
	f, err := num.Float64()
	if err != nil {
		return parsedNumber{}, false, fmt.Errorf("invalid json.Number %q: %w", num.String(), err)
	}
	return parsedNumber{floatVal: f}, true, nil
}

func compareInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func compareFloat64(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}
