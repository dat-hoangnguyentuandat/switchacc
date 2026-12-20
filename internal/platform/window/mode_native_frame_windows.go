//go:build windows

package window

import "unsafe"

type nativeFrameStrategy struct{}

func (s *nativeFrameStrategy) Mode() FramelessMode {
	return FramelessModeNativeFrame
}

func (s *nativeFrameStrategy) ApplyStyle(hwnd uintptr) {
	style := getWindowLongPtr(hwnd, gwlStyle)
	style &^= wsPopup
	style |= wsCaption | wsThickFrame | wsMinimizeBox | wsMaximizeBox | wsSysMenu
	setWindowLongPtr(hwnd, gwlStyle, style)

	if procDwmSetWindowAttribute.Find() == nil {
		pref := uint32(dwmwcpRound)
		_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&pref)), unsafe.Sizeof(pref))
	}

	if procDwmExtendFrameIntoClientArea.Find() == nil {
		margins := dwmMargins{CxLeftWidth: 0, CxRightWidth: 0, CyTopHeight: 1, CyBottomHeight: 0}
		_, _, _ = procDwmExtendFrameIntoClientArea.Call(hwnd, uintptr(unsafe.Pointer(&margins)))
	}

	syncFramelessSurfaceGeometry(hwnd)
}

func (s *nativeFrameStrategy) HandleMessage(hwnd uintptr, msg uint32, wParam, lParam uintptr, _ *win32SubclassState) (uintptr, bool) {
	if msg != wmNCCalcSize || wParam == 0 || lParam == 0 {
		return 0, false
	}

	if procIsIconic.Find() == nil {
		if min, _, _ := procIsIconic.Call(hwnd); min != 0 {
			return 0, true
		}
	}

	isMax := false
	if procIsZoomed.Find() == nil {
		if z, _, _ := procIsZoomed.Call(hwnd); z != 0 {
			isMax = true
		}
	}
	if isMax {
		if work, ok := effectiveMaximizedWorkRect(hwnd); ok {
			params := (*ncCalcSizeParams)(unsafe.Pointer(lParam))
			params.Rgrc[0] = work
		}
	}
	return 0, true
}

func (s *nativeFrameStrategy) Reset() {}
