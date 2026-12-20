//go:build windows

package window

import (
	"sync"
	"unsafe"
)

const (
	idcSizeNS   = 32645
	idcSizeWE   = 32644
	idcSizeNWSE = 32642
	idcSizeNESW = 32643
)

type popupCompatStrategy struct {
	mu              sync.Mutex
	resizing        bool
	resizeHit       FramelessHitResult
	startCursor     Point
	startRect       Rect
	lastAppliedRect Rect
}

func (s *popupCompatStrategy) Mode() FramelessMode {
	return FramelessModePopupCompat
}

func (s *popupCompatStrategy) ApplyStyle(hwnd uintptr) {
	style := getWindowLongPtr(hwnd, gwlStyle)
	style &^= wsCaption | wsThickFrame
	style |= wsPopup | wsMinimizeBox | wsMaximizeBox | wsSysMenu
	setWindowLongPtr(hwnd, gwlStyle, style)

	exStyle := getWindowLongPtr(hwnd, gwlExStyle)
	exStyle &^= wsExDlgModalFrame | wsExWindowEdge | wsExClientEdge | wsExStaticEdge
	setWindowLongPtr(hwnd, gwlExStyle, exStyle)

	syncFramelessSurfaceGeometry(hwnd)
}

func queryScreenCursorPos(hwnd uintptr, lParam uintptr, isClientCoords bool) Point {
	if procGetCursorPos.Find() == nil {
		var pt winPoint
		if r1, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt))); r1 != 0 {
			return Point{X: pt.X, Y: pt.Y}
		}
	}
	pt := winPoint{
		X: int32(int16(lParam & 0xffff)),
		Y: int32(int16((lParam >> 16) & 0xffff)),
	}
	if isClientCoords && procClientToScreen.Find() == nil {
		_, _, _ = procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
	}
	return Point{X: pt.X, Y: pt.Y}
}

func (s *popupCompatStrategy) isResizing() bool {
	s.mu.Lock()
	r := s.resizing
	s.mu.Unlock()
	return r
}

func (s *popupCompatStrategy) activeResizeHit() FramelessHitResult {
	s.mu.Lock()
	var hit FramelessHitResult
	if s.resizing {
		hit = s.resizeHit
	}
	s.mu.Unlock()
	return hit
}

func (s *popupCompatStrategy) beginResize(hit FramelessHitResult, startCursor Point, startRect Rect) {
	s.mu.Lock()
	s.resizing = true
	s.resizeHit = hit
	s.startCursor = startCursor
	s.startRect = startRect
	s.lastAppliedRect = startRect
	s.mu.Unlock()
}

func (s *popupCompatStrategy) stepResize(curCursor Point, minW, minH int32) (Rect, bool) {
	s.mu.Lock()
	if !s.resizing {
		s.mu.Unlock()
		return Rect{}, false
	}
	next := ComputePopupResizeRect(s.startRect, s.startCursor, curCursor, s.resizeHit, minW, minH)
	if next == s.lastAppliedRect {
		s.mu.Unlock()
		return Rect{}, false
	}
	s.lastAppliedRect = next
	s.mu.Unlock()
	return next, true
}

func (s *popupCompatStrategy) endResize() bool {
	s.mu.Lock()
	was := s.resizing
	s.resizing = false
	s.resizeHit = 0
	s.mu.Unlock()
	return was
}

func cursorResourceForHit(hit FramelessHitResult) uintptr {
	switch hit {
	case HitLeft, HitRight:
		return idcSizeWE
	case HitTop, HitBottom:
		return idcSizeNS
	case HitTopLeft, HitBottomRight:
		return idcSizeNWSE
	case HitTopRight, HitBottomLeft:
		return idcSizeNESW
	default:
		return 0
	}
}

func applyResizeCursor(hit FramelessHitResult) bool {
	resID := cursorResourceForHit(hit)
	if resID == 0 {
		return false
	}
	if procLoadCursorW.Find() != nil || procSetCursor.Find() != nil {
		return false
	}
	hCur, _, _ := procLoadCursorW.Call(0, resID)
	if hCur == 0 {
		return false
	}
	_, _, _ = procSetCursor.Call(hCur)
	return true
}

func (s *popupCompatStrategy) HandleMessage(hwnd uintptr, msg uint32, wParam, lParam uintptr, state *win32SubclassState) (uintptr, bool) {
	switch msg {
	case wmNCCalcSize:
		if wParam == 0 || lParam == 0 {
			return 0, false
		}
		if procIsIconic.Find() == nil {
			if min, _, _ := procIsIconic.Call(hwnd); min != 0 {
				return 0, true
			}
		}
		if procIsZoomed.Find() == nil {
			if z, _, _ := procIsZoomed.Call(hwnd); z != 0 {
				if work, ok := effectiveMaximizedWorkRect(hwnd); ok {
					params := (*ncCalcSizeParams)(unsafe.Pointer(lParam))
					params.Rgrc[0] = work
				}
			}
		}
		return 0, true

	case wmSetCursor:
		if hit := s.activeResizeHit(); hit != 0 {
			if applyResizeCursor(hit) {
				return 1, true
			}
		}
		ht := FramelessHitResult(lParam & 0xffff)
		if applyResizeCursor(ht) {
			return 1, true
		}
		return 0, false

	case wmNCLButtonDown:
		hit := FramelessHitResult(wParam)
		if cursorResourceForHit(hit) == 0 {
			return 0, false
		}
		if procIsZoomed.Find() == nil {
			if z, _, _ := procIsZoomed.Call(hwnd); z != 0 {
				return 0, true
			}
		}
		var rc Rect
		if procGetWindowRect.Find() == nil {
			if r1, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); r1 == 0 {
				return 0, false
			}
		}
		cur := queryScreenCursorPos(hwnd, lParam, false)
		s.beginResize(hit, cur, rc)
		if procSetCapture.Find() == nil {
			_, _, _ = procSetCapture.Call(hwnd)
		}
		applyResizeCursor(hit)
		if state != nil && state.cfg.OnEnterSizeMove != nil {
			state.cfg.OnEnterSizeMove()
		}
		return 0, true

	case wmNCLButtonDblClk:
		if FramelessHitResult(wParam) == HitCaption {
			toggleMaximizePlatform()
			return 0, true
		}
		return 0, false

	case wmMouseMove:
		if !s.isResizing() {
			return 0, false
		}
		var minW, minH int32
		if state != nil {
			dpi := getWindowDPI(hwnd)
			minW = scaleMinTrackPx(state.cfg.MinLogicalWidth, dpi)
			minH = scaleMinTrackPx(state.cfg.MinLogicalHeight, dpi)
		}
		cur := queryScreenCursorPos(hwnd, lParam, true)
		if next, changed := s.stepResize(cur, minW, minH); changed {
			if procSetWindowPos.Find() == nil {
				_, _, _ = procSetWindowPos.Call(
					hwnd,
					0,
					uintptr(next.Left),
					uintptr(next.Top),
					uintptr(next.Right-next.Left),
					uintptr(next.Bottom-next.Top),
					swpNoZOrder|swpNoActivate,
				)
			}
		}
		return 0, true

	case wmLButtonUp:
		if s.endResize() {
			if procReleaseCapture.Find() == nil {
				_, _, _ = procReleaseCapture.Call()
			}
			if state != nil && state.cfg.OnExitSizeMove != nil {
				state.cfg.OnExitSizeMove()
			}
			return 0, true
		}
		return 0, false

	case wmCaptureChanged:
		if s.endResize() {
			if state != nil && state.cfg.OnExitSizeMove != nil {
				state.cfg.OnExitSizeMove()
			}
		}
		return 0, false
	}

	return 0, false
}

func (s *popupCompatStrategy) Reset() {
	if s.endResize() {
		if procReleaseCapture.Find() == nil {
			_, _, _ = procReleaseCapture.Call()
		}
	}
}
