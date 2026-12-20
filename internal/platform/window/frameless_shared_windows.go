//go:build windows

package window

import (
	"math"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	restoreWindowMsgName = "switchacc_RestoreFromTray"

	gwlStyle    = ^uintptr(15) // -16
	gwlExStyle  = ^uintptr(19) // -20
	gwlpWndProc = ^uintptr(3)  // -4

	wsCaption     = 0x00C00000
	wsThickFrame  = 0x00040000
	wsMinimizeBox = 0x00020000
	wsMaximizeBox = 0x00010000
	wsSysMenu     = 0x00080000
	wsPopup       = 0x80000000
	wsVisible     = 0x10000000

	wsExDlgModalFrame = 0x00000001
	wsExWindowEdge    = 0x00000100
	wsExClientEdge    = 0x00000200
	wsExStaticEdge    = 0x00020000

	swpNoSize         = 0x0001
	swpNoMove         = 0x0002
	swpNoZOrder       = 0x0004
	swpNoActivate     = 0x0010
	swpFrameChanged   = 0x0020
	swpAsyncWindowPos = 0x4000

	rdwInvalidate  = 0x0001
	rdwErase       = 0x0004
	rdwAllChildren = 0x0080
	rdwUpdateNow   = 0x0100
	rdwFrame       = 0x0400

	monitorDefaultToNearest = 2
	msgfltAllow             = 1

	dwmwaUseImmersiveDarkMode   = 20
	dwmwaWindowCornerPreference = 33
	dwmwcpRound                 = 2

	wmDestroy         = 0x0002
	wmSize            = 0x0005
	wmActivate        = 0x0006
	wmSetCursor       = 0x0020
	wmGetMinMaxInfo   = 0x0024
	wmNCCalcSize      = 0x0083
	wmNCHitTest       = 0x0084
	wmNCLButtonDown   = 0x00A1
	wmNCLButtonDblClk = 0x00A3
	wmMouseMove       = 0x0200
	wmLButtonUp       = 0x0202
	wmCaptureChanged  = 0x0215
	wmEnterSizeMove   = 0x0231
	wmExitSizeMove    = 0x0232
	wmMouseLeave      = 0x02A3

	sizeRestored  = 0
	sizeMinimized = 1
	sizeMaximized = 2
)

var (
	moduser32 = windows.NewLazySystemDLL("user32.dll")
	moddwmapi = windows.NewLazySystemDLL("dwmapi.dll")
	modgdi32  = windows.NewLazySystemDLL("gdi32.dll")

	procSetWindowPos                = moduser32.NewProc("SetWindowPos")
	procFindWindowW                 = moduser32.NewProc("FindWindowW")
	procShowWindow                  = moduser32.NewProc("ShowWindow")
	procIsZoomed                    = moduser32.NewProc("IsZoomed")
	procIsIconic                    = moduser32.NewProc("IsIconic")
	procSetForegroundWindow         = moduser32.NewProc("SetForegroundWindow")
	procRegisterWindowMessageW      = moduser32.NewProc("RegisterWindowMessageW")
	procGetWindowRect               = moduser32.NewProc("GetWindowRect")
	procEnumWindows                 = moduser32.NewProc("EnumWindows")
	procGetWindowThreadProcessId    = moduser32.NewProc("GetWindowThreadProcessId")
	procGetWindowTextW              = moduser32.NewProc("GetWindowTextW")
	procIsWindowVisible             = moduser32.NewProc("IsWindowVisible")
	procGetWindowLongPtrW           = moduser32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW           = moduser32.NewProc("SetWindowLongPtrW")
	procGetWindowLongW              = moduser32.NewProc("GetWindowLongW")
	procSetWindowLongW              = moduser32.NewProc("SetWindowLongW")
	procCallWindowProcW             = moduser32.NewProc("CallWindowProcW")
	procDefWindowProcW              = moduser32.NewProc("DefWindowProcW")
	procMonitorFromWindow           = moduser32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW             = moduser32.NewProc("GetMonitorInfoW")
	procGetDpiForWindow             = moduser32.NewProc("GetDpiForWindow")
	procClientToScreen              = moduser32.NewProc("ClientToScreen")
	procRedrawWindow                = moduser32.NewProc("RedrawWindow")
	procChangeWindowMessageFilterEx = moduser32.NewProc("ChangeWindowMessageFilterEx")
	procGetCursorPos                = moduser32.NewProc("GetCursorPos")
	procSetCapture                  = moduser32.NewProc("SetCapture")
	procReleaseCapture              = moduser32.NewProc("ReleaseCapture")
	procLoadCursorW                 = moduser32.NewProc("LoadCursorW")
	procSetCursor                   = moduser32.NewProc("SetCursor")
	procGetSystemMetrics            = moduser32.NewProc("GetSystemMetrics")
	procEnumDisplayDevicesW         = moduser32.NewProc("EnumDisplayDevicesW")
	procCreateWindowExW             = moduser32.NewProc("CreateWindowExW")
	procDestroyWindow               = moduser32.NewProc("DestroyWindow")
	procGetDC                       = moduser32.NewProc("GetDC")
	procReleaseDC                   = moduser32.NewProc("ReleaseDC")

	procDwmSetWindowAttribute        = moddwmapi.NewProc("DwmSetWindowAttribute")
	procDwmExtendFrameIntoClientArea = moddwmapi.NewProc("DwmExtendFrameIntoClientArea")

	procChoosePixelFormat = modgdi32.NewProc("ChoosePixelFormat")
	procSetPixelFormat    = modgdi32.NewProc("SetPixelFormat")
)

type winPoint struct {
	X int32
	Y int32
}

type winMonitorInfo struct {
	CbSize    uint32
	RcMonitor Rect
	RcWork    Rect
	DwFlags   uint32
}

type dwmMargins struct {
	CxLeftWidth    int32
	CxRightWidth   int32
	CyTopHeight    int32
	CyBottomHeight int32
}

type minMaxInfo struct {
	PtReserved     winPoint
	PtMaxSize      winPoint
	PtMaxPosition  winPoint
	PtMinTrackSize winPoint
	PtMaxTrackSize winPoint
}

// Win32 supplies a native address in LPARAM for these messages. Copy only
// the documented structure while the synchronous callback owns the buffer.
var moveMemory = windows.NewLazySystemDLL("kernel32.dll").NewProc("RtlMoveMemory")

func setClientRect(lParam uintptr, work Rect) {
	// The first RECT in NCCALCSIZE_PARAMS contains the proposed client area.
	moveMemory.Call(lParam, uintptr(unsafe.Pointer(&work)), unsafe.Sizeof(work))
}

type framelessModeStrategy interface {
	Mode() FramelessMode
	ApplyStyle(hwnd uintptr)
	HandleMessage(hwnd uintptr, msg uint32, wParam, lParam uintptr, state *win32SubclassState) (uintptr, bool)
	Reset()
}

type win32SubclassState struct {
	hwnd        uintptr
	origWndProc uintptr
	cfg         FramelessConfig
	strategy    framelessModeStrategy
}

var (
	framelessMu           sync.Mutex
	framelessState        *win32SubclassState
	framelessCallbackOnce sync.Once
	framelessCallbackPtr  uintptr

	restoreMsgOnce sync.Once
	restoreMsgID   uint32
)

func getRestoreWindowMessage() uint32 {
	restoreMsgOnce.Do(func() {
		if procRegisterWindowMessageW.Find() != nil {
			return
		}
		ptr, err := windows.UTF16PtrFromString(restoreWindowMsgName)
		if err != nil {
			return
		}
		r1, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(ptr)))
		restoreMsgID = uint32(r1)
	})
	return restoreMsgID
}

func getWindowLongPtr(hwnd uintptr, index uintptr) uintptr {
	if procGetWindowLongPtrW.Find() == nil {
		r1, _, _ := procGetWindowLongPtrW.Call(hwnd, index)
		return r1
	}
	if procGetWindowLongW.Find() == nil {
		r1, _, _ := procGetWindowLongW.Call(hwnd, index)
		return r1
	}
	return 0
}

func setWindowLongPtr(hwnd uintptr, index uintptr, value uintptr) uintptr {
	if procSetWindowLongPtrW.Find() == nil {
		r1, _, _ := procSetWindowLongPtrW.Call(hwnd, index, value)
		return r1
	}
	if procSetWindowLongW.Find() == nil {
		r1, _, _ := procSetWindowLongW.Call(hwnd, index, value)
		return r1
	}
	return 0
}

func getWindowDPI(hwnd uintptr) uint32 {
	if procGetDpiForWindow.Find() == nil {
		r1, _, _ := procGetDpiForWindow.Call(hwnd)
		if r1 > 0 {
			return uint32(r1)
		}
	}
	return 96
}

func getMonitorWorkArea(hwnd uintptr) (Rect, Rect, bool) {
	if procMonitorFromWindow.Find() != nil || procGetMonitorInfoW.Find() != nil {
		return Rect{}, Rect{}, false
	}
	hMon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	if hMon == 0 {
		return Rect{}, Rect{}, false
	}
	var mi winMonitorInfo
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	r1, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
	if r1 == 0 {
		return Rect{}, Rect{}, false
	}
	return mi.RcWork, mi.RcMonitor, true
}

func effectiveMaximizedWorkRect(hwnd uintptr) (Rect, bool) {
	work, _, ok := getMonitorWorkArea(hwnd)
	return work, ok
}

func allowRestoreMessageThroughUIPI(hwnd uintptr) {
	msgID := getRestoreWindowMessage()
	if msgID == 0 || procChangeWindowMessageFilterEx.Find() != nil {
		return
	}
	_, _, _ = procChangeWindowMessageFilterEx.Call(hwnd, uintptr(msgID), msgfltAllow, 0)
}

func isCurrentThreadWindowOwner(hwnd uintptr) bool {
	if hwnd == 0 || procGetWindowThreadProcessId.Find() != nil {
		return false
	}
	var pid uint32
	tid, _, _ := procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return uint32(tid) == windows.GetCurrentThreadId()
}

func syncFramelessSurfaceGeometry(hwnd uintptr) {
	if hwnd == 0 || procSetWindowPos.Find() != nil {
		return
	}
	if procIsWindowVisible.Find() == nil {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return
		}
	}
	if procIsIconic.Find() == nil {
		min, _, _ := procIsIconic.Call(hwnd)
		if min != 0 {
			return
		}
	}

	flags := uintptr(swpNoMove | swpNoSize | swpNoZOrder | swpNoActivate | swpFrameChanged)
	if !isCurrentThreadWindowOwner(hwnd) {
		_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, flags|swpAsyncWindowPos)
		return
	}

	isMax := false
	if procIsZoomed.Find() == nil {
		z, _, _ := procIsZoomed.Call(hwnd)
		isMax = z != 0
	}

	var rc Rect
	if !isMax && procGetWindowRect.Find() == nil {
		r1, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		if r1 != 0 && rc.Right > rc.Left && rc.Bottom > rc.Top {
			w := rc.Right - rc.Left
			h := rc.Bottom - rc.Top
			_, _, _ = procSetWindowPos.Call(hwnd, 0, uintptr(rc.Left), uintptr(rc.Top), uintptr(w+1), uintptr(h), swpNoZOrder|swpNoActivate|swpFrameChanged)
			_, _, _ = procSetWindowPos.Call(hwnd, 0, uintptr(rc.Left), uintptr(rc.Top), uintptr(w), uintptr(h), swpNoZOrder|swpNoActivate|swpFrameChanged)
			if procRedrawWindow.Find() == nil {
				_, _, _ = procRedrawWindow.Call(hwnd, 0, 0, rdwInvalidate|rdwErase|rdwFrame|rdwAllChildren|rdwUpdateNow)
			}
			return
		}
	}

	_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, flags)
	if procRedrawWindow.Find() == nil {
		_, _, _ = procRedrawWindow.Call(hwnd, 0, 0, rdwInvalidate|rdwErase|rdwFrame|rdwAllChildren|rdwUpdateNow)
	}
}

func newFramelessStrategy(mode FramelessMode) framelessModeStrategy {
	if mode == FramelessModeNativeFrame {
		return &nativeFrameStrategy{}
	}
	return &popupCompatStrategy{}
}

func scaleMinTrackPx(minDip float32, dpi uint32) int32 {
	if minDip <= 0 {
		return 0
	}
	if dpi == 0 {
		dpi = 96
	}
	return int32(math.Ceil(float64(minDip) * float64(dpi) / 96.0))
}

func installFramelessSubclassPlatform(cfg FramelessConfig) bool {
	hwnd := uintptr(GetMainHandle())
	if hwnd == 0 {
		return false
	}

	if cfg.MinLogicalWidth <= 0 {
		cfg.MinLogicalWidth = 640
	}
	if cfg.MinLogicalHeight <= 0 {
		cfg.MinLogicalHeight = 360
	}
	if cfg.ResizeBorderDip <= 0 {
		cfg.ResizeBorderDip = 7
	}
	if cfg.CornerGripDip <= 0 {
		cfg.CornerGripDip = 14
	}

	framelessCallbackOnce.Do(func() {
		framelessCallbackPtr = syscall.NewCallback(framelessWndProc)
	})

	env := probeDisplayEnvironment(hwnd)
	mode := SelectFramelessMode(env)

	framelessMu.Lock()
	if framelessState != nil && framelessState.hwnd == hwnd {
		framelessState.cfg = cfg
		if framelessState.strategy == nil || framelessState.strategy.Mode() != mode {
			if framelessState.strategy != nil {
				framelessState.strategy.Reset()
			}
			framelessState.strategy = newFramelessStrategy(mode)
			framelessState.strategy.ApplyStyle(hwnd)
		}
		framelessMu.Unlock()
		allowRestoreMessageThroughUIPI(hwnd)
		return true
	}

	if framelessState != nil && framelessState.hwnd != 0 {
		prev := framelessState
		framelessState = nil
		if prev.strategy != nil {
			prev.strategy.Reset()
		}
		if prev.origWndProc != 0 && getWindowLongPtr(prev.hwnd, gwlpWndProc) == framelessCallbackPtr {
			setWindowLongPtr(prev.hwnd, gwlpWndProc, prev.origWndProc)
		}
	}

	strategy := newFramelessStrategy(mode)
	orig := setWindowLongPtr(hwnd, gwlpWndProc, framelessCallbackPtr)
	if orig == 0 {
		framelessMu.Unlock()
		return false
	}

	state := &win32SubclassState{
		hwnd:        hwnd,
		origWndProc: orig,
		cfg:         cfg,
		strategy:    strategy,
	}
	framelessState = state
	framelessMu.Unlock()

	strategy.ApplyStyle(hwnd)
	allowRestoreMessageThroughUIPI(hwnd)
	return true
}

func uninstallFramelessSubclassPlatform() {
	framelessMu.Lock()
	state := framelessState
	framelessState = nil
	framelessMu.Unlock()

	if state == nil {
		return
	}
	if state.strategy != nil {
		state.strategy.Reset()
	}
	if state.hwnd != 0 && state.origWndProc != 0 {
		if getWindowLongPtr(state.hwnd, gwlpWndProc) == framelessCallbackPtr {
			setWindowLongPtr(state.hwnd, gwlpWndProc, state.origWndProc)
		}
	}
}

func updateFramelessDarkModePlatform(dark bool) {
	hwnd := uintptr(GetMainHandle())
	if hwnd == 0 || procDwmSetWindowAttribute.Find() != nil {
		return
	}
	var val uint32
	if dark {
		val = 1
	}
	_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&val)), unsafe.Sizeof(val))
}

func framelessWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	framelessMu.Lock()
	state := framelessState
	var orig uintptr
	var cfg FramelessConfig
	var strategy framelessModeStrategy
	if state != nil && state.hwnd == hwnd {
		orig = state.origWndProc
		cfg = state.cfg
		strategy = state.strategy
	}
	framelessMu.Unlock()

	if orig == 0 {
		ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret
	}

	if restoreMsg := getRestoreWindowMessage(); restoreMsg != 0 && msg == restoreMsg {
		if cfg.OnRestoreRequest != nil {
			cfg.OnRestoreRequest()
		}
		return 0
	}

	if strategy != nil {
		if res, handled := strategy.HandleMessage(hwnd, msg, wParam, lParam, state); handled {
			return res
		}
	}

	switch msg {
	case wmGetMinMaxInfo:
		if lParam != 0 {
			var mmi minMaxInfo
			moveMemory.Call(uintptr(unsafe.Pointer(&mmi)), lParam, unsafe.Sizeof(mmi))
			dpi := getWindowDPI(hwnd)
			if minW := scaleMinTrackPx(cfg.MinLogicalWidth, dpi); minW > 0 {
				mmi.PtMinTrackSize.X = minW
			}
			if minH := scaleMinTrackPx(cfg.MinLogicalHeight, dpi); minH > 0 {
				mmi.PtMinTrackSize.Y = minH
			}
			if work, mon, ok := getMonitorWorkArea(hwnd); ok {
				mmi.PtMaxPosition.X = work.Left - mon.Left
				mmi.PtMaxPosition.Y = work.Top - mon.Top
				mmi.PtMaxSize.X = work.Right - work.Left
				mmi.PtMaxSize.Y = work.Bottom - work.Top
			}
			moveMemory.Call(lParam, uintptr(unsafe.Pointer(&mmi)), unsafe.Sizeof(mmi))
			return 0
		}

	case wmNCHitTest:
		var winRect Rect
		if procGetWindowRect.Find() == nil {
			_, _, _ = procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&winRect)))
		}
		var origin winPoint
		if procClientToScreen.Find() == nil {
			_, _, _ = procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin)))
		}
		dpi := getWindowDPI(hwnd)
		isMax := false
		if procIsZoomed.Find() == nil {
			z, _, _ := procIsZoomed.Call(hwnd)
			isMax = z != 0
		}
		var zone CaptionZone
		if cfg.QueryCaptionZone != nil {
			zone = cfg.QueryCaptionZone()
		}
		sx := int32(int16(lParam & 0xffff))
		sy := int32(int16((lParam >> 16) & 0xffff))
		hit := ResolveFramelessHitTest(
			sx, sy,
			winRect,
			Point{X: origin.X, Y: origin.Y},
			dpi,
			isMax,
			cfg.ResizeBorderDip,
			cfg.CornerGripDip,
			zone,
		)
		return uintptr(hit)

	case wmEnterSizeMove:
		if cfg.OnEnterSizeMove != nil {
			cfg.OnEnterSizeMove()
		}

	case wmExitSizeMove:
		if cfg.OnExitSizeMove != nil {
			cfg.OnExitSizeMove()
		}

	case wmSize:
		if cfg.OnMinimizedChange != nil {
			cfg.OnMinimizedChange(wParam == sizeMinimized)
		}
		if cfg.OnMaximizeChange != nil {
			cfg.OnMaximizeChange(wParam == sizeMaximized)
		}

	case wmActivate:
		if cfg.OnFocusChange != nil {
			cfg.OnFocusChange((wParam & 0xffff) != 0)
		}

	case wmCaptureChanged:
		if cfg.OnCaptureCancel != nil {
			cfg.OnCaptureCancel()
		}

	case wmMouseLeave:
		if cfg.OnClientMouseLeave != nil {
			cfg.OnClientMouseLeave()
		}

	case wmDestroy:
		framelessMu.Lock()
		if framelessState != nil && framelessState.hwnd == hwnd {
			if framelessState.strategy != nil {
				framelessState.strategy.Reset()
			}
			framelessState = nil
		}
		framelessMu.Unlock()
		if getWindowLongPtr(hwnd, gwlpWndProc) == framelessCallbackPtr {
			setWindowLongPtr(hwnd, gwlpWndProc, orig)
		}
	}

	ret, _, _ := procCallWindowProcW.Call(orig, hwnd, uintptr(msg), wParam, lParam)
	return ret
}
