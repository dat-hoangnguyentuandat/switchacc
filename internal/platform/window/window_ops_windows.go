//go:build windows

package window

import (
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	hwndTopMost   = ^uintptr(0) // -1
	hwndNoTopMost = ^uintptr(1) // -2

	swShowNormal    = 1
	swShowMaximized = 3
	swShow          = 5
	swMinimize      = 6
	swRestore       = 9

	mbOK          = 0x00000000
	mbIconError   = 0x00000010
	mbSystemModal = 0x00001000
)

func setAlwaysOnTopPlatform(title string, onTop bool) bool {
	if procSetWindowPos.Find() != nil {
		return false
	}

	hwnd := uintptr(GetMainHandle())
	if hwnd == 0 && strings.TrimSpace(title) != "" && procFindWindowW.Find() == nil {
		if titlePtr, err := windows.UTF16PtrFromString(title); err == nil {
			h, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(titlePtr)))
			hwnd = h
		}
	}
	if hwnd == 0 {
		return false
	}

	insertAfter := hwndNoTopMost
	if onTop {
		insertAfter = hwndTopMost
	}
	r1, _, _ := procSetWindowPos.Call(hwnd, insertAfter, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	return r1 != 0
}

func minimizePlatform() bool {
	hwnd := uintptr(GetMainHandle())
	if hwnd == 0 {
		return false
	}
	r1, _, _ := procShowWindow.Call(hwnd, swMinimize)
	return r1 != 0
}

func isMaximizedPlatform() bool {
	hwnd := uintptr(GetMainHandle())
	if hwnd == 0 {
		return false
	}
	r1, _, _ := procIsZoomed.Call(hwnd)
	return r1 != 0
}

func toggleMaximizePlatform() bool {
	hwnd := uintptr(GetMainHandle())
	if hwnd == 0 {
		return false
	}
	cmd := uintptr(swShowMaximized)
	if isMaximizedPlatform() {
		cmd = swRestore
	}
	r1, _, _ := procShowWindow.Call(hwnd, cmd)
	return r1 != 0
}

func isMinimizedPlatform() bool {
	hwnd := uintptr(GetMainHandle())
	if hwnd == 0 || procIsIconic.Find() != nil {
		return false
	}
	r1, _, _ := procIsIconic.Call(hwnd)
	return r1 != 0
}

func restoreAndFocusPlatform() bool {
	hwnd := uintptr(GetMainHandle())
	if hwnd == 0 {
		return false
	}

	_, _, _ = procShowWindow.Call(hwnd, swShow)
	if procIsIconic.Find() == nil {
		if min, _, _ := procIsIconic.Call(hwnd); min != 0 {
			_, _, _ = procShowWindow.Call(hwnd, swRestore)
		}
		if min, _, _ := procIsIconic.Call(hwnd); min != 0 {
			_, _, _ = procShowWindow.Call(hwnd, swShowNormal)
		}
	} else {
		_, _, _ = procShowWindow.Call(hwnd, swRestore)
	}

	var rc Rect
	if r1, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); r1 != 0 {
		if rc.Left <= -10000 || rc.Top <= -10000 {
			if work, _, ok := getMonitorWorkArea(hwnd); ok {
				w := rc.Right - rc.Left
				h := rc.Bottom - rc.Top
				if w <= 0 {
					w = 960
				}
				if h <= 0 {
					h = 640
				}
				x := work.Left + (work.Right-work.Left-w)/2
				y := work.Top + (work.Bottom-work.Top-h)/2
				_, _, _ = procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoZOrder)
			}
		}
	}

	if procRedrawWindow.Find() == nil {
		_, _, _ = procRedrawWindow.Call(hwnd, 0, 0, rdwInvalidate|rdwErase|rdwFrame|rdwAllChildren|rdwUpdateNow)
	}
	_, _, _ = procSetForegroundWindow.Call(hwnd)
	return true
}

func focusWindowPlatform(h Handle) bool {
	hwnd := uintptr(h)
	if hwnd == 0 {
		return false
	}
	if procIsIconic.Find() == nil {
		if min, _, _ := procIsIconic.Call(hwnd); min != 0 {
			_, _, _ = procShowWindow.Call(hwnd, swRestore)
		}
	}
	r1, _, _ := procSetForegroundWindow.Call(hwnd)
	return r1 != 0
}

func findWindowsByPIDOrTitlePlatform(pids []int, titleSubstr string) ([]Handle, error) {
	pidSet := make(map[uint32]bool, len(pids))
	for _, p := range pids {
		if p > 0 {
			pidSet[uint32(p)] = true
		}
	}
	needle := strings.ToLower(strings.TrimSpace(titleSubstr))

	var found []Handle
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		if vis, _, _ := procIsWindowVisible.Call(hwnd); vis == 0 {
			return 1
		}
		var pid uint32
		_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pidSet[pid] {
			found = append(found, Handle(hwnd))
			return 1
		}
		if needle != "" {
			var buf [256]uint16
			n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
			if n > 0 {
				title := strings.ToLower(syscall.UTF16ToString(buf[:n]))
				if strings.Contains(title, needle) {
					found = append(found, Handle(hwnd))
				}
			}
		}
		return 1
	})

	_, _, _ = procEnumWindows.Call(cb, 0)
	return found, nil
}

func showStartupErrorPlatform(title, message string) {
	if testing.Testing() {
		return
	}
	t := strings.TrimSpace(title)
	if t == "" {
		t = "switchacc"
	}
	titlePtr, err1 := windows.UTF16PtrFromString(t)
	msgPtr, err2 := windows.UTF16PtrFromString(message)
	if err1 != nil || err2 != nil {
		return
	}
	_, _ = windows.MessageBox(0, msgPtr, titlePtr, mbOK|mbIconError|mbSystemModal)
}
