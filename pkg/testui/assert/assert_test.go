package assert_test

import (
	"errors"
	"testing"

	"wx_channel/pkg/testui/assert"
)

func TestPassingAssertions(t *testing.T) {
	assert.Equal(t, struct{ Value int }{Value: 1}, struct{ Value int }{Value: 1})
	assert.NotEqual(t, 1, 2)
	assert.True(t, true)
	assert.False(t, false)
	assert.Nil(t, (*int)(nil))
	assert.NotNil(t, new(int))
	assert.Zero(t, 0)
	assert.NotZero(t, 1)
	assert.Empty(t, []string{})
	assert.NotEmpty(t, []string{"value"})
	assert.Len(t, "abc", 3)
	assert.Contains(t, []string{"a", "b"}, "b")
	assert.Contains(t, "testui", "ui")
	assert.NoError(t, nil)
	assert.Error(t, errors.New("failure"))
	assert.EqualError(t, errors.New("failure"), "failure")
	assert.Greater(t, 2, 1)
	assert.GreaterOrEqual(t, 2, 2)
	assert.LessOrEqual(t, 1, 2)
	assert.InDelta(t, 1.0, 1.001, 0.01)
	assert.DirExists(t, t.TempDir())
}
