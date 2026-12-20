package window

import (
	"fmt"
	"math"
	"os"
	"reflect"
	"sync"
	"unsafe"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"
)

type Handle uintptr

type Point struct {
	X int32
	Y int32
}

type Rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type DipRect struct {
	LeftDip   float32
	TopDip    float32
	RightDip  float32
	BottomDip float32
}

type CaptionZone struct {
	Scale           float32
	LeftDip         float32
	TopDip          float32
	RightDip        float32
	BottomDip       float32
	OverlayActive   bool
	InteractiveRect DipRect
}

type FramelessHitResult uintptr

const (
	HitClient      FramelessHitResult = 1
	HitCaption     FramelessHitResult = 2
	HitLeft        FramelessHitResult = 10
	HitRight       FramelessHitResult = 11
	HitTop         FramelessHitResult = 12
	HitTopLeft     FramelessHitResult = 13
	HitTopRight    FramelessHitResult = 14
	HitBottom      FramelessHitResult = 15
	HitBottomLeft  FramelessHitResult = 16
	HitBottomRight FramelessHitResult = 17
)

type FramelessConfig struct {
	MinLogicalWidth    float32
	MinLogicalHeight   float32
	ResizeBorderDip    int32
	CornerGripDip      int32
	QueryCaptionZone   func() CaptionZone
	OnEnterSizeMove    func()
	OnExitSizeMove     func()
	OnMinimizedChange  func(bool)
	OnFocusChange      func(bool)
	OnMaximizeChange   func(bool)
	OnCaptureCancel    func()
	OnClientMouseLeave func()
	OnRestoreRequest   func()
}

var (
	mainHandleMu sync.RWMutex
	mainHandle   Handle
)

func SetMainHandle(h Handle) {
	mainHandleMu.Lock()
	mainHandle = h
	mainHandleMu.Unlock()
}

func GetMainHandle() Handle {
	mainHandleMu.RLock()
	h := mainHandle
	mainHandleMu.RUnlock()
	return h
}

func BindMainWindow(w any) {
	mainHandleMu.Lock()
	mainHandle = 0
	mainHandleMu.Unlock()

	if w == nil {
		return
	}
	switch v := w.(type) {
	case Handle:
		SetMainHandle(v)
		return
	case uintptr:
		SetMainHandle(Handle(v))
		return
	case driver.NativeWindow:
		v.RunNative(func(ctx any) {
			if h := extractHWNDFromContext(ctx); h != 0 {
				SetMainHandle(h)
			}
		})
	}
}

func extractHWNDFromContext(ctx any) Handle {
	if ctx == nil {
		return 0
	}
	v := reflect.ValueOf(ctx)
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return 0
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return 0
	}
	f := v.FieldByName("HWND")
	if !f.IsValid() {
		return 0
	}
	switch f.Kind() {
	case reflect.Uintptr, reflect.Uint, reflect.Uint64, reflect.Uint32:
		return Handle(f.Uint())
	case reflect.UnsafePointer, reflect.Ptr:
		return Handle(f.Pointer())
	}
	return 0
}

func HasNativeWindow(w fyne.Window) bool {
	if w == nil {
		return false
	}
	nw, ok := w.(driver.NativeWindow)
	if !ok {
		return false
	}
	var found bool
	nw.RunNative(func(ctx any) {
		found = extractNativeWindowHandle(ctx) != 0
	})
	return found
}

func extractNativeWindowHandle(ctx any) uintptr {
	if ctx == nil {
		return 0
	}
	v := reflect.ValueOf(ctx)
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return 0
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return 0
	}
	for _, fieldName := range []string{"HWND", "NSWindow", "WindowHandle", "WaylandSurface"} {
		f := v.FieldByName(fieldName)
		if !f.IsValid() {
			continue
		}
		switch f.Kind() {
		case reflect.Uintptr, reflect.Uint, reflect.Uint64, reflect.Uint32:
			if u := f.Uint(); u != 0 {
				return uintptr(u)
			}
		case reflect.UnsafePointer, reflect.Ptr:
			if p := f.Pointer(); p != 0 {
				return p
			}
		}
	}
	return 0
}

func ShowStartupError(title, message string) {
	_, _ = fmt.Fprintln(os.Stderr, message)
	showStartupErrorPlatform(title, message)
}

func SetAlwaysOnTop(title string, onTop bool) bool {
	return setAlwaysOnTopPlatform(title, onTop)
}

func Minimize() bool {
	return minimizePlatform()
}

func IsMaximized() bool {
	return isMaximizedPlatform()
}

func ToggleMaximize() bool {
	return toggleMaximizePlatform()
}

func IsMinimized() bool {
	return isMinimizedPlatform()
}

func RestoreAndFocus() bool {
	return restoreAndFocusPlatform()
}

func FocusWindow(h Handle) bool {
	return focusWindowPlatform(h)
}

func FindWindowsByPIDOrTitle(pids []int, titleSubstr string) ([]Handle, error) {
	return findWindowsByPIDOrTitlePlatform(pids, titleSubstr)
}

func InstallFramelessSubclass(cfg FramelessConfig) bool {
	return installFramelessSubclassPlatform(cfg)
}

func UninstallFramelessSubclass() {
	uninstallFramelessSubclassPlatform()
}

func UpdateFramelessDarkMode(dark bool) {
	updateFramelessDarkModePlatform(dark)
}

func scaleDipToPx(dip int32, dpi uint32) int32 {
	if dip <= 0 {
		return 0
	}
	if dpi == 0 {
		dpi = 96
	}
	px := int32(math.Round(float64(dip) * float64(dpi) / 96.0))
	if px < 1 {
		return 1
	}
	return px
}

func ResolveFramelessHitTest(
	screenX, screenY int32,
	winRect Rect,
	clientOrigin Point,
	dpi uint32,
	isMaximized bool,
	resizeBorderDip int32,
	cornerGripDip int32,
	zone CaptionZone,
) FramelessHitResult {
	if dpi == 0 {
		dpi = 96
	}
	if resizeBorderDip <= 0 {
		resizeBorderDip = 7
	}
	if cornerGripDip <= 0 {
		cornerGripDip = 14
	}

	if !isMaximized &&
		winRect.Left < winRect.Right &&
		winRect.Top < winRect.Bottom &&
		screenX >= winRect.Left && screenX < winRect.Right &&
		screenY >= winRect.Top && screenY < winRect.Bottom {

		border := scaleDipToPx(resizeBorderDip, dpi)
		corner := scaleDipToPx(cornerGripDip, dpi)
		if corner < border {
			corner = border
		}

		onLeft := screenX < winRect.Left+border
		onRight := screenX >= winRect.Right-border
		onTop := screenY < winRect.Top+border
		onBottom := screenY >= winRect.Bottom-border

		inLeftCorner := screenX < winRect.Left+corner
		inRightCorner := screenX >= winRect.Right-corner
		inTopCorner := screenY < winRect.Top+corner
		inBottomCorner := screenY >= winRect.Bottom-corner

		switch {
		case (onTop && inLeftCorner) || (onLeft && inTopCorner):
			return HitTopLeft
		case (onTop && inRightCorner) || (onRight && inTopCorner):
			return HitTopRight
		case (onBottom && inLeftCorner) || (onLeft && inBottomCorner):
			return HitBottomLeft
		case (onBottom && inRightCorner) || (onRight && inBottomCorner):
			return HitBottomRight
		case onLeft:
			return HitLeft
		case onRight:
			return HitRight
		case onTop:
			return HitTop
		case onBottom:
			return HitBottom
		}
	}

	if zone.OverlayActive {
		return HitClient
	}

	scale := zone.Scale
	if scale <= 0 {
		scale = float32(dpi) / 96.0
	}
	if scale <= 0 {
		scale = 1
	}

	localX := float32(screenX-clientOrigin.X) / scale
	localY := float32(screenY-clientOrigin.Y) / scale

	if zone.RightDip > zone.LeftDip && zone.BottomDip > zone.TopDip {
		if localX >= zone.LeftDip && localX < zone.RightDip &&
			localY >= zone.TopDip && localY < zone.BottomDip {
			ir := zone.InteractiveRect
			if ir.RightDip > ir.LeftDip && ir.BottomDip > ir.TopDip &&
				localX >= ir.LeftDip && localX < ir.RightDip &&
				localY >= ir.TopDip && localY < ir.BottomDip {
				return HitClient
			}
			return HitCaption
		}
	}

	return HitClient
}

func ComputePopupResizeRect(
	startRect Rect,
	startCursor Point,
	curCursor Point,
	hit FramelessHitResult,
	minW, minH int32,
) Rect {
	dx := curCursor.X - startCursor.X
	dy := curCursor.Y - startCursor.Y
	if minW <= 0 {
		minW = 1
	}
	if minH <= 0 {
		minH = 1
	}

	out := startRect
	switch hit {
	case HitLeft, HitTopLeft, HitBottomLeft:
		out.Left = startRect.Left + dx
		if out.Right-out.Left < minW {
			out.Left = out.Right - minW
		}
	case HitRight, HitTopRight, HitBottomRight:
		out.Right = startRect.Right + dx
		if out.Right-out.Left < minW {
			out.Right = out.Left + minW
		}
	}

	switch hit {
	case HitTop, HitTopLeft, HitTopRight:
		out.Top = startRect.Top + dy
		if out.Bottom-out.Top < minH {
			out.Top = out.Bottom - minH
		}
	case HitBottom, HitBottomLeft, HitBottomRight:
		out.Bottom = startRect.Bottom + dy
		if out.Bottom-out.Top < minH {
			out.Bottom = out.Top + minH
		}
	}

	return out
}

var _ = unsafe.Pointer(nil)
