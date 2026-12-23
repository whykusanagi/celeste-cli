package tui

import (
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"
)

// Use a real movable HGLOBAL, never the runner's clipboard. Check that
// the native reader unlocks the handle and copies before ownership expires.
func TestWindowsClipboardEncoder(t *testing.T) {
	raw := testClipboardDIB(32, 16, 32, 40)
	const moveable = 0x2
	alloc := clipboardKernel32.NewProc("GlobalAlloc")
	free := clipboardKernel32.NewProc("GlobalFree")
	flags := clipboardKernel32.NewProc("GlobalFlags")
	handle, _, _ := alloc.Call(moveable, uintptr(len(raw)))
	require.NotZero(t, handle)
	defer func() {
		remaining, _, _ := free.Call(handle)
		require.Zero(t, remaining)
	}()
	ptr, _, _ := globalLock.Call(handle)
	require.NotZero(t, ptr)
	copyMemory.Call(ptr, uintptr(unsafe.Pointer(&raw[0])), uintptr(len(raw)))
	globalUnlock.Call(handle)
	data := copyClipboardData(handle, false)
	state, _, _ := flags.Call(handle)
	require.Zero(t, state&0xff, "HGLOBAL still locked")
	im, err := decodeClipboardBytes(t.Context(), data, false)
	require.NoError(t, err)
	require.Equal(t, 32, im.Width)
	require.Equal(t, 16, im.Height)
	require.Equal(t, "png", im.Format)
}
