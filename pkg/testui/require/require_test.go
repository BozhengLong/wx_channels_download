package require_test

import (
	"errors"
	"testing"
	"time"

	"wx_channel/pkg/testui/require"
)

func TestPassingRequirements(t *testing.T) {
	require.Equal(t, 1, 1)
	require.NotEqual(t, 1, 2)
	require.NoError(t, nil)
	require.NotNil(t, new(int))
	require.True(t, true)
	require.False(t, false)
	require.Nil(t, (*int)(nil))
	require.Len(t, []int{1}, 1)
	require.Empty(t, "")
	require.NotEmpty(t, "value")
	require.Contains(t, "testui", "ui")
	require.Error(t, errors.New("failure"))
	require.EqualError(t, errors.New("failure"), "failure")
	require.Zero(t, 0)
	require.NotZero(t, 1)
	require.Greater(t, 2, 1)
	require.GreaterOrEqual(t, 2, 2)
	require.LessOrEqual(t, 1, 2)
	require.InDelta(t, 1, 1.001, 0.01)
	require.DirExists(t, t.TempDir())
	require.Eventually(t, func() bool { return true }, time.Second, time.Millisecond)
}
