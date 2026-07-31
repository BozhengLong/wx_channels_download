package assert

import (
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"
)

// AnError is a reusable non-nil error for assertion tests.
var AnError = errors.New("assert.AnError general error for testing")

// TestingT is the assertion subset implemented by *testing.T.
type TestingT interface {
	Helper()
	Errorf(format string, args ...any)
}

func Equal(t TestingT, expected, actual any, msgAndArgs ...any) bool {
	t.Helper()
	if reflect.DeepEqual(expected, actual) {
		return true
	}
	return fail(t, fmt.Sprintf("not equal:\nexpected: %#v\nactual  : %#v", expected, actual), msgAndArgs...)
}

func NotEqual(t TestingT, expected, actual any, msgAndArgs ...any) bool {
	t.Helper()
	if !reflect.DeepEqual(expected, actual) {
		return true
	}
	return fail(t, fmt.Sprintf("values are equal: %#v", actual), msgAndArgs...)
}

func True(t TestingT, value bool, msgAndArgs ...any) bool {
	t.Helper()
	if value {
		return true
	}
	return fail(t, "expected true", msgAndArgs...)
}

func False(t TestingT, value bool, msgAndArgs ...any) bool {
	t.Helper()
	if !value {
		return true
	}
	return fail(t, "expected false", msgAndArgs...)
}

func Nil(t TestingT, value any, msgAndArgs ...any) bool {
	t.Helper()
	if isNil(value) {
		return true
	}
	return fail(t, fmt.Sprintf("expected nil, got %#v", value), msgAndArgs...)
}

func NotNil(t TestingT, value any, msgAndArgs ...any) bool {
	t.Helper()
	if !isNil(value) {
		return true
	}
	return fail(t, "expected non-nil value", msgAndArgs...)
}

func Zero(t TestingT, value any, msgAndArgs ...any) bool {
	t.Helper()
	if isZero(value) {
		return true
	}
	return fail(t, fmt.Sprintf("expected zero value, got %#v", value), msgAndArgs...)
}

func NotZero(t TestingT, value any, msgAndArgs ...any) bool {
	t.Helper()
	if !isZero(value) {
		return true
	}
	return fail(t, "expected non-zero value", msgAndArgs...)
}

func Empty(t TestingT, value any, msgAndArgs ...any) bool {
	t.Helper()
	if isEmpty(value) {
		return true
	}
	return fail(t, fmt.Sprintf("expected empty value, got %#v", value), msgAndArgs...)
}

func NotEmpty(t TestingT, value any, msgAndArgs ...any) bool {
	t.Helper()
	if !isEmpty(value) {
		return true
	}
	return fail(t, "expected non-empty value", msgAndArgs...)
}

func Len(t TestingT, value any, expected int, msgAndArgs ...any) bool {
	t.Helper()
	actual, ok := length(value)
	if ok && actual == expected {
		return true
	}
	if !ok {
		return fail(t, fmt.Sprintf("%T has no length", value), msgAndArgs...)
	}
	return fail(t, fmt.Sprintf("length mismatch: expected %d, got %d", expected, actual), msgAndArgs...)
}

func Contains(t TestingT, container, element any, msgAndArgs ...any) bool {
	t.Helper()
	if contains(container, element) {
		return true
	}
	return fail(t, fmt.Sprintf("%#v does not contain %#v", container, element), msgAndArgs...)
}

func NoError(t TestingT, err error, msgAndArgs ...any) bool {
	t.Helper()
	if err == nil {
		return true
	}
	return fail(t, fmt.Sprintf("unexpected error: %v", err), msgAndArgs...)
}

func Error(t TestingT, err error, msgAndArgs ...any) bool {
	t.Helper()
	if err != nil {
		return true
	}
	return fail(t, "expected an error", msgAndArgs...)
}

func EqualError(t TestingT, err error, expected string, msgAndArgs ...any) bool {
	t.Helper()
	if err != nil && err.Error() == expected {
		return true
	}
	actual := "<nil>"
	if err != nil {
		actual = err.Error()
	}
	return fail(t, fmt.Sprintf("error mismatch: expected %q, got %q", expected, actual), msgAndArgs...)
}

func Greater(t TestingT, left, right any, msgAndArgs ...any) bool {
	t.Helper()
	cmp, ok := compareOrdered(left, right)
	if ok && cmp > 0 {
		return true
	}
	return fail(t, fmt.Sprintf("expected %#v to be greater than %#v", left, right), msgAndArgs...)
}

func GreaterOrEqual(t TestingT, left, right any, msgAndArgs ...any) bool {
	t.Helper()
	cmp, ok := compareOrdered(left, right)
	if ok && cmp >= 0 {
		return true
	}
	return fail(t, fmt.Sprintf("expected %#v to be greater than or equal to %#v", left, right), msgAndArgs...)
}

func LessOrEqual(t TestingT, left, right any, msgAndArgs ...any) bool {
	t.Helper()
	cmp, ok := compareOrdered(left, right)
	if ok && cmp <= 0 {
		return true
	}
	return fail(t, fmt.Sprintf("expected %#v to be less than or equal to %#v", left, right), msgAndArgs...)
}

func InDelta(t TestingT, expected, actual, delta any, msgAndArgs ...any) bool {
	t.Helper()
	e, eOK := number(expected)
	a, aOK := number(actual)
	d, dOK := number(delta)
	if eOK && aOK && dOK && math.Abs(e-a) <= d {
		return true
	}
	return fail(t, fmt.Sprintf("expected %#v and %#v to differ by at most %#v", expected, actual, delta), msgAndArgs...)
}

func DirExists(t TestingT, path string, msgAndArgs ...any) bool {
	t.Helper()
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		return true
	}
	if err != nil {
		return fail(t, fmt.Sprintf("directory %q does not exist: %v", path, err), msgAndArgs...)
	}
	return fail(t, fmt.Sprintf("%q is not a directory", path), msgAndArgs...)
}

func fail(t TestingT, failure string, msgAndArgs ...any) bool {
	t.Helper()
	message := userMessage(msgAndArgs...)
	if message != "" {
		t.Errorf("%s\nmessage: %s", failure, message)
	} else {
		t.Errorf("%s", failure)
	}
	return false
}

func userMessage(msgAndArgs ...any) string {
	if len(msgAndArgs) == 0 {
		return ""
	}
	if format, ok := msgAndArgs[0].(string); ok {
		if len(msgAndArgs) > 1 {
			return interpolateMessage(format, msgAndArgs[1:])
		}
		return format
	}
	var builder strings.Builder
	for _, item := range msgAndArgs {
		builder.WriteString(fmt.Sprint(item))
	}
	return builder.String()
}

// interpolateMessage supports the common testing verbs without forwarding a
// dynamic format string to fmt.Printf. This also keeps go vet from treating
// every assertion as a printf wrapper.
func interpolateMessage(format string, args []any) string {
	var builder strings.Builder
	argIndex := 0
	for i := 0; i < len(format); {
		if format[i] != '%' || i+1 >= len(format) {
			builder.WriteByte(format[i])
			i++
			continue
		}
		if format[i+1] == '%' {
			builder.WriteByte('%')
			i += 2
			continue
		}

		verbEnd := i + 1
		for verbEnd < len(format) && !strings.ContainsRune("vTsqdoxXfFeEgGcp", rune(format[verbEnd])) {
			verbEnd++
		}
		if verbEnd >= len(format) || argIndex >= len(args) {
			builder.WriteByte(format[i])
			i++
			continue
		}

		verb := format[verbEnd]
		arg := args[argIndex]
		switch verb {
		case 'q':
			builder.WriteString(fmt.Sprintf("%q", arg))
		case 'T':
			builder.WriteString(fmt.Sprintf("%T", arg))
		default:
			builder.WriteString(fmt.Sprint(arg))
		}
		argIndex++
		i = verbEnd + 1
	}
	for ; argIndex < len(args); argIndex++ {
		builder.WriteByte(' ')
		builder.WriteString(fmt.Sprint(args[argIndex]))
	}
	return builder.String()
}

func isNil(value any) bool {
	if value == nil {
		return true
	}
	ref := reflect.ValueOf(value)
	switch ref.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return ref.IsNil()
	default:
		return false
	}
}

func isZero(value any) bool {
	if value == nil {
		return true
	}
	return reflect.ValueOf(value).IsZero()
}

func isEmpty(value any) bool {
	if value == nil {
		return true
	}
	ref := reflect.ValueOf(value)
	switch ref.Kind() {
	case reflect.Array, reflect.Chan, reflect.Map, reflect.Slice, reflect.String:
		return ref.Len() == 0
	default:
		return ref.IsZero()
	}
}

func length(value any) (int, bool) {
	if value == nil {
		return 0, false
	}
	ref := reflect.ValueOf(value)
	switch ref.Kind() {
	case reflect.Array, reflect.Chan, reflect.Map, reflect.Slice, reflect.String:
		return ref.Len(), true
	default:
		return 0, false
	}
}

func contains(container, element any) bool {
	if container == nil {
		return false
	}
	ref := reflect.ValueOf(container)
	switch ref.Kind() {
	case reflect.String:
		elementString, ok := element.(string)
		return ok && strings.Contains(ref.String(), elementString)
	case reflect.Map:
		key := reflect.ValueOf(element)
		return key.IsValid() && key.Type().AssignableTo(ref.Type().Key()) && ref.MapIndex(key).IsValid()
	case reflect.Array, reflect.Slice:
		for i := 0; i < ref.Len(); i++ {
			if reflect.DeepEqual(ref.Index(i).Interface(), element) {
				return true
			}
		}
	}
	return false
}

func compareOrdered(left, right any) (int, bool) {
	leftNumber, leftOK := number(left)
	rightNumber, rightOK := number(right)
	if leftOK && rightOK {
		switch {
		case leftNumber < rightNumber:
			return -1, true
		case leftNumber > rightNumber:
			return 1, true
		default:
			return 0, true
		}
	}
	leftString, leftOK := left.(string)
	rightString, rightOK := right.(string)
	if leftOK && rightOK {
		return strings.Compare(leftString, rightString), true
	}
	return 0, false
}

func number(value any) (float64, bool) {
	if value == nil {
		return 0, false
	}
	ref := reflect.ValueOf(value)
	switch ref.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(ref.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return float64(ref.Uint()), true
	case reflect.Float32, reflect.Float64:
		return ref.Float(), true
	default:
		return 0, false
	}
}
