package require

import (
	"fmt"
	"time"

	"wx_channel/pkg/testui/assert"
)

// TestingT is the assertion subset implemented by *testing.T.
type TestingT interface {
	assert.TestingT
	FailNow()
}

func Equal(t TestingT, expected, actual any, msgAndArgs ...any) {
	t.Helper()
	if !assert.Equal(t, expected, actual, msgAndArgs...) {
		t.FailNow()
	}
}

func NotEqual(t TestingT, expected, actual any, msgAndArgs ...any) {
	t.Helper()
	if !assert.NotEqual(t, expected, actual, msgAndArgs...) {
		t.FailNow()
	}
}

func NoError(t TestingT, err error, msgAndArgs ...any) {
	t.Helper()
	if !assert.NoError(t, err, msgAndArgs...) {
		t.FailNow()
	}
}

func NotNil(t TestingT, value any, msgAndArgs ...any) {
	t.Helper()
	if !assert.NotNil(t, value, msgAndArgs...) {
		t.FailNow()
	}
}

func True(t TestingT, value bool, msgAndArgs ...any) {
	t.Helper()
	if !assert.True(t, value, msgAndArgs...) {
		t.FailNow()
	}
}

func False(t TestingT, value bool, msgAndArgs ...any) {
	t.Helper()
	if !assert.False(t, value, msgAndArgs...) {
		t.FailNow()
	}
}

func Nil(t TestingT, value any, msgAndArgs ...any) {
	t.Helper()
	if !assert.Nil(t, value, msgAndArgs...) {
		t.FailNow()
	}
}

func Len(t TestingT, value any, expected int, msgAndArgs ...any) {
	t.Helper()
	if !assert.Len(t, value, expected, msgAndArgs...) {
		t.FailNow()
	}
}

func Empty(t TestingT, value any, msgAndArgs ...any) {
	t.Helper()
	if !assert.Empty(t, value, msgAndArgs...) {
		t.FailNow()
	}
}

func NotEmpty(t TestingT, value any, msgAndArgs ...any) {
	t.Helper()
	if !assert.NotEmpty(t, value, msgAndArgs...) {
		t.FailNow()
	}
}

func Contains(t TestingT, container, element any, msgAndArgs ...any) {
	t.Helper()
	if !assert.Contains(t, container, element, msgAndArgs...) {
		t.FailNow()
	}
}

func Error(t TestingT, err error, msgAndArgs ...any) {
	t.Helper()
	if !assert.Error(t, err, msgAndArgs...) {
		t.FailNow()
	}
}

func EqualError(t TestingT, err error, expected string, msgAndArgs ...any) {
	t.Helper()
	if !assert.EqualError(t, err, expected, msgAndArgs...) {
		t.FailNow()
	}
}

func Zero(t TestingT, value any, msgAndArgs ...any) {
	t.Helper()
	if !assert.Zero(t, value, msgAndArgs...) {
		t.FailNow()
	}
}

func NotZero(t TestingT, value any, msgAndArgs ...any) {
	t.Helper()
	if !assert.NotZero(t, value, msgAndArgs...) {
		t.FailNow()
	}
}

func Greater(t TestingT, left, right any, msgAndArgs ...any) {
	t.Helper()
	if !assert.Greater(t, left, right, msgAndArgs...) {
		t.FailNow()
	}
}

func GreaterOrEqual(t TestingT, left, right any, msgAndArgs ...any) {
	t.Helper()
	if !assert.GreaterOrEqual(t, left, right, msgAndArgs...) {
		t.FailNow()
	}
}

func LessOrEqual(t TestingT, left, right any, msgAndArgs ...any) {
	t.Helper()
	if !assert.LessOrEqual(t, left, right, msgAndArgs...) {
		t.FailNow()
	}
}

func InDelta(t TestingT, expected, actual, delta any, msgAndArgs ...any) {
	t.Helper()
	if !assert.InDelta(t, expected, actual, delta, msgAndArgs...) {
		t.FailNow()
	}
}

func DirExists(t TestingT, path string, msgAndArgs ...any) {
	t.Helper()
	if !assert.DirExists(t, path, msgAndArgs...) {
		t.FailNow()
	}
}

func Eventually(t TestingT, condition func() bool, waitFor, tick time.Duration, msgAndArgs ...any) {
	t.Helper()
	if tick <= 0 {
		tick = time.Millisecond
	}
	deadline := time.Now().Add(waitFor)
	for {
		if condition() {
			return
		}
		if !time.Now().Before(deadline) {
			message := fmt.Sprintf("condition was not satisfied within %s", waitFor)
			if len(msgAndArgs) > 0 {
				message += ": "
				for _, item := range msgAndArgs {
					message += fmt.Sprint(item)
				}
			}
			assert.True(t, false, message)
			t.FailNow()
			return
		}
		sleepFor := tick
		if remaining := time.Until(deadline); remaining < sleepFor {
			sleepFor = remaining
		}
		if sleepFor > 0 {
			time.Sleep(sleepFor)
		}
	}
}
