package tui

import (
	"context"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	clipboardUser32         = windows.NewLazySystemDLL("user32.dll")
	clipboardKernel32       = windows.NewLazySystemDLL("kernel32.dll")
	openClipboard           = clipboardUser32.NewProc("OpenClipboard")
	closeClipboard          = clipboardUser32.NewProc("CloseClipboard")
	registerClipboardFormat = clipboardUser32.NewProc("RegisterClipboardFormatW")
	getClipboardData        = clipboardUser32.NewProc("GetClipboardData")
	globalSize              = clipboardKernel32.NewProc("GlobalSize")
	globalLock              = clipboardKernel32.NewProc("GlobalLock")
	globalUnlock            = clipboardKernel32.NewProc("GlobalUnlock")
	copyMemory              = clipboardKernel32.NewProc("RtlMoveMemory")
	clipboardRead           sync.Mutex
)

// A delayed-render clipboard owner can block GetClipboardData. Cancellation
// drops the result immediately. Keep at most one pending native call until
// Windows returns and the owning thread can release its clipboard handles.
func platformClipboardImage(ctx context.Context) (UserImage, error) {
	if ctx.Err() != nil || !clipboardRead.TryLock() {
		return UserImage{}, errClipboardImage
	}
	done := make(chan imageLoaded, 1)
	go func() {
		defer clipboardRead.Unlock()
		raw, png := clipboardBytes(ctx)
		im, err := decodeClipboardBytes(ctx, raw, png)
		done <- imageLoaded{image: im, err: err}
	}()
	select {
	case <-ctx.Done():
		return UserImage{}, ctx.Err()
	case result := <-done:
		return result.image, result.err
	}
}

// Keep OpenClipboard, its borrowed handles and CloseClipboard on one thread.
// Copy before closing, then do all decoding outside the clipboard lock.
func clipboardBytes(ctx context.Context) ([]byte, bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for i := 0; ; i++ {
		if ctx.Err() != nil {
			return nil, false
		}
		if ok, _, _ := openClipboard.Call(0); ok != 0 {
			break
		}
		if i >= 5 {
			return nil, false
		}
		select {
		case <-ctx.Done():
			return nil, false
		case <-time.After(20 * time.Millisecond):
		}
	}
	defer func() { _, _, _ = closeClipboard.Call() }()
	name, _ := windows.UTF16PtrFromString("PNG")
	png, _, _ := registerClipboardFormat.Call(uintptr(unsafe.Pointer(name)))
	// Windows synthesizes CF_DIB from CF_BITMAP. Requesting the packed
	// format avoids treating a device-dependent HBITMAP as memory.
	const cfDIB, cfDIBV5 = 8, 17
	for _, format := range []uintptr{png, cfDIB, cfDIBV5} {
		if format == 0 || ctx.Err() != nil {
			continue
		}
		handle, _, _ := getClipboardData.Call(format)
		if handle != 0 && ctx.Err() == nil {
			return copyClipboardData(handle, format == png), format == png
		}
	}
	return nil, false
}

func copyClipboardData(handle uintptr, png bool) []byte {
	limit := uintptr(maxClipboardDIBBytes)
	if png {
		limit = maxImageBytes
	}
	size, _, _ := globalSize.Call(handle)
	if size == 0 || size > limit {
		return nil
	}
	src, _, _ := globalLock.Call(handle)
	if src == 0 {
		return nil
	}
	defer func() { _, _, _ = globalUnlock.Call(handle) }()
	raw := make([]byte, size)
	_, _, _ = copyMemory.Call(uintptr(unsafe.Pointer(&raw[0])), src, size)
	return raw
}
