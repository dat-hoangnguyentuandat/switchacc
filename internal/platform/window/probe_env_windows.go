//go:build windows

package window

import (
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"switchacc/internal/core/brand"
)

const (
	envFramelessMode       = "TCS_FRAMELESS_MODE"
	legacyEnvFramelessMode = "AS_FRAMELESS_MODE"

	smRemoteSession = 0x1000

	displayDeviceActive        = 0x00000001
	displayDevicePrimaryDevice = 0x00000004

	glVendor   = 0x1F00
	glRenderer = 0x1F01

	pfdDoubleBuffer  = 0x00000001
	pfdDrawToWindow  = 0x00000004
	pfdSupportOpenGL = 0x00000020
	pfdTypeRGBA      = 0
	pfdMainPlane     = 0
)

type winMonitorInfoExW struct {
	CbSize    uint32
	RcMonitor Rect
	RcWork    Rect
	DwFlags   uint32
	SzDevice  [32]uint16
}

type winDisplayDeviceW struct {
	Cb           uint32
	DeviceName   [32]uint16
	DeviceString [128]uint16
	StateFlags   uint32
	DeviceID     [128]uint16
	DeviceKey    [128]uint16
}

type winPixelFormatDescriptor struct {
	NSize           uint16
	NVersion        uint16
	DwFlags         uint32
	IPixelType      byte
	CColorBits      byte
	CRedBits        byte
	CRedShift       byte
	CGreenBits      byte
	CGreenShift     byte
	CBlueBits       byte
	CBlueShift      byte
	CAlphaBits      byte
	CAlphaShift     byte
	CAccumBits      byte
	CAccumRedBits   byte
	CAccumGreenBits byte
	CAccumBlueBits  byte
	CAccumAlphaBits byte
	CDepthBits      byte
	CStencilBits    byte
	CAuxBuffers     byte
	ILayerType      byte
	BReserved       byte
	DwLayerMask     uint32
	DwVisibleMask   uint32
	DwDamageMask    uint32
}

func probeDisplayEnvironment(hwnd uintptr) DisplayEnvironment {
	var env DisplayEnvironment

	major, minor, build := windows.RtlGetNtVersionNumbers()
	env.OSMajor = major
	env.OSMinor = minor
	env.OSBuild = build & 0xFFFF

	if procGetSystemMetrics.Find() == nil {
		if r1, _, _ := procGetSystemMetrics.Call(smRemoteSession); r1 != 0 {
			env.IsRemoteSession = true
		}
	}

	env.AdapterDeviceName, env.AdapterDeviceStr, env.AdapterDeviceID = queryWindowMonitorAdapter(hwnd)
	env.GLVendor, env.GLRenderer = queryOpenGLVendorRenderer(hwnd)
	env.ModeOverride = brand.GetenvWithLegacy(envFramelessMode, legacyEnvFramelessMode)
	return env
}

func queryWindowMonitorAdapter(hwnd uintptr) (string, string, string) {
	var targetDevName string
	if hwnd != 0 && procMonitorFromWindow.Find() == nil && procGetMonitorInfoW.Find() == nil {
		hMon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
		if hMon != 0 {
			var mi winMonitorInfoExW
			mi.CbSize = uint32(unsafe.Sizeof(mi))
			if r1, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); r1 != 0 {
				targetDevName = strings.TrimSpace(syscall.UTF16ToString(mi.SzDevice[:]))
			}
		}
	}

	if procEnumDisplayDevicesW.Find() != nil {
		return targetDevName, "", ""
	}

	var fallbackName, fallbackStr, fallbackID string
	for idx := uint32(0); idx < 32; idx++ {
		var dd winDisplayDeviceW
		dd.Cb = uint32(unsafe.Sizeof(dd))
		r1, _, _ := procEnumDisplayDevicesW.Call(0, uintptr(idx), uintptr(unsafe.Pointer(&dd)), 0)
		if r1 == 0 {
			break
		}
		if dd.StateFlags&displayDeviceActive == 0 {
			continue
		}
		name := strings.TrimSpace(syscall.UTF16ToString(dd.DeviceName[:]))
		desc := strings.TrimSpace(syscall.UTF16ToString(dd.DeviceString[:]))
		id := strings.TrimSpace(syscall.UTF16ToString(dd.DeviceID[:]))

		if targetDevName != "" && strings.EqualFold(name, targetDevName) {
			return name, desc, id
		}
		if dd.StateFlags&displayDevicePrimaryDevice != 0 {
			fallbackName, fallbackStr, fallbackID = name, desc, id
		} else if fallbackName == "" && fallbackStr == "" {
			fallbackName, fallbackStr, fallbackID = name, desc, id
		}
	}

	return fallbackName, fallbackStr, fallbackID
}

func readBoundedGLString(ptr uintptr, maxLen int) string {
	if ptr == 0 || maxLen <= 0 {
		return ""
	}
	buf := unsafe.Slice((*byte)(unsafe.Pointer(ptr)), maxLen)
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}

func queryOpenGLVendorRenderer(hwnd uintptr) (string, string) {
	glMod, err := windows.LoadLibrary("opengl32.dll")
	if err != nil {
		return "", ""
	}
	defer func() {
		_ = windows.FreeLibrary(glMod)
	}()

	pWglGetCurrent, err := windows.GetProcAddress(glMod, "wglGetCurrentContext")
	if err != nil {
		return "", ""
	}
	pGlGetString, err := windows.GetProcAddress(glMod, "glGetString")
	if err != nil {
		return "", ""
	}

	if curCtx, _, _ := syscall.SyscallN(pWglGetCurrent); curCtx != 0 {
		vPtr, _, _ := syscall.SyscallN(pGlGetString, glVendor)
		rPtr, _, _ := syscall.SyscallN(pGlGetString, glRenderer)
		return strings.TrimSpace(readBoundedGLString(vPtr, 256)), strings.TrimSpace(readBoundedGLString(rPtr, 256))
	}

	pWglCreate, err := windows.GetProcAddress(glMod, "wglCreateContext")
	if err != nil {
		return "", ""
	}
	pWglMakeCurrent, err := windows.GetProcAddress(glMod, "wglMakeCurrent")
	if err != nil {
		return "", ""
	}
	pWglDelete, err := windows.GetProcAddress(glMod, "wglDeleteContext")
	if err != nil {
		return "", ""
	}

	if procCreateWindowExW.Find() != nil ||
		procDestroyWindow.Find() != nil ||
		procGetDC.Find() != nil ||
		procReleaseDC.Find() != nil ||
		procChoosePixelFormat.Find() != nil ||
		procSetPixelFormat.Find() != nil {
		return "", ""
	}

	x, y := int32(0), int32(0)
	if hwnd != 0 && procGetWindowRect.Find() == nil {
		var rc Rect
		if r1, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); r1 != 0 {
			x, y = rc.Left, rc.Top
		}
	}

	className, _ := windows.UTF16PtrFromString("STATIC")
	title, _ := windows.UTF16PtrFromString("")
	probeHwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		0,
		uintptr(x), uintptr(y), 1, 1,
		0, 0, 0, 0,
	)
	if probeHwnd == 0 {
		return "", ""
	}
	defer procDestroyWindow.Call(probeHwnd)

	hdc, _, _ := procGetDC.Call(probeHwnd)
	if hdc == 0 {
		return "", ""
	}
	defer procReleaseDC.Call(probeHwnd, hdc)

	pfd := winPixelFormatDescriptor{
		NSize:      uint16(unsafe.Sizeof(winPixelFormatDescriptor{})),
		NVersion:   1,
		DwFlags:    pfdDrawToWindow | pfdSupportOpenGL | pfdDoubleBuffer,
		IPixelType: pfdTypeRGBA,
		CColorBits: 24,
		CDepthBits: 16,
		ILayerType: pfdMainPlane,
	}
	pf, _, _ := procChoosePixelFormat.Call(hdc, uintptr(unsafe.Pointer(&pfd)))
	if pf == 0 {
		return "", ""
	}
	okSet, _, _ := procSetPixelFormat.Call(hdc, pf, uintptr(unsafe.Pointer(&pfd)))
	if okSet == 0 {
		return "", ""
	}

	hglrc, _, _ := syscall.SyscallN(pWglCreate, hdc)
	if hglrc == 0 {
		return "", ""
	}
	defer func() {
		_, _, _ = syscall.SyscallN(pWglDelete, hglrc)
	}()

	made, _, _ := syscall.SyscallN(pWglMakeCurrent, hdc, hglrc)
	if made == 0 {
		return "", ""
	}
	defer func() {
		_, _, _ = syscall.SyscallN(pWglMakeCurrent, 0, 0)
	}()

	vPtr, _, _ := syscall.SyscallN(pGlGetString, glVendor)
	rPtr, _, _ := syscall.SyscallN(pGlGetString, glRenderer)
	return strings.TrimSpace(readBoundedGLString(vPtr, 256)), strings.TrimSpace(readBoundedGLString(rPtr, 256))
}
