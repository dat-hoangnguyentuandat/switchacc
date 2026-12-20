//go:build windows

package webui

import (
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"switchacc/internal/platform/lock"
	"switchacc/internal/platform/window"
)

const singleInstanceMutexName = "switchacc_SingleInstance_Mutex"

// SingleInstanceLock guards single-instance execution of switchacc on Windows.
type SingleInstanceLock struct {
	mu    sync.Mutex
	guard *lock.Guard
}

func enablePerMonitorDPIV2() {
	user32DLL := windows.NewLazySystemDLL("user32.dll")
	proc := user32DLL.NewProc("SetProcessDpiAwarenessContext")
	if proc.Find() == nil {
		ctx := ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
		_, _, _ = proc.Call(ctx)
	}
}

func wakeExistingWindowInCurrentSession(title string) bool {
	if title == "" {
		title = "switchacc"
	}
	user32DLL := windows.NewLazySystemDLL("user32.dll")
	registerWindowMessage := user32DLL.NewProc("RegisterWindowMessageW")
	postMessage := user32DLL.NewProc("PostMessageW")
	findWindow := user32DLL.NewProc("FindWindowW")

	msgName, _ := syscall.UTF16PtrFromString("switchacc_RestoreFromTray")
	msgID, _, _ := registerWindowMessage.Call(uintptr(unsafe.Pointer(msgName)))

	titlePtr, _ := syscall.UTF16PtrFromString(title)
	hwnd, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(titlePtr)))
	if hwnd != 0 {
		if msgID != 0 {
			_, _, _ = postMessage.Call(hwnd, msgID, 0, 0)
		}
		window.FocusWindow(window.Handle(hwnd))
		return true
	}

	if msgID != 0 {
		const hwndBroadcast = 0xFFFF
		_, _, _ = postMessage.Call(hwndBroadcast, msgID, 0, 0)
		return true
	}
	return false
}

// TryAcquireSingleInstance acquires the process-wide single-instance mutex.
func TryAcquireSingleInstance(windowTitle string) (*SingleInstanceLock, bool) {
	enablePerMonitorDPIV2()
	guard, _, err := lock.TryAcquire(singleInstanceMutexName)
	if err != nil || guard == nil {
		wakeExistingWindowInCurrentSession(windowTitle)
		return nil, false
	}
	return &SingleInstanceLock{guard: guard}, true
}

func (l *SingleInstanceLock) Release() {
	if l == nil {
		return
	}
	l.mu.Lock()
	g := l.guard
	l.guard = nil
	l.mu.Unlock()
	if g != nil {
		_ = g.Release()
	}
}
