//go:build windows

package glfallback

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	dpiAwarenessContextPerMonitorAwareV2 = ^uintptr(3) // (DPI_AWARENESS_CONTEXT)-4
	dpiAwarenessPerMonitorAware          = 2
	processPerMonitorDPIAware            = 2

	pfdDrawToWindow  = 0x00000004
	pfdSupportOpenGL = 0x00000020
	pfdDoubleBuffer  = 0x00000001
	pfdTypeRGBA      = 0
	pfdMainPlane     = 0

	glRenderer = 0x1F01
	glVersion  = 0x1F02

	smRemoteSession            = 0x1000
	displayDeviceActive        = 0x00000001
	displayDevicePrimaryDevice = 0x00000004
)

var (
	moduser32 = windows.NewLazySystemDLL("user32.dll")
	modshcore = windows.NewLazySystemDLL("shcore.dll")
	modgdi32  = windows.NewLazySystemDLL("gdi32.dll")

	procSetProcessDpiAwarenessContext       = moduser32.NewProc("SetProcessDpiAwarenessContext")
	procGetThreadDpiAwarenessContext        = moduser32.NewProc("GetThreadDpiAwarenessContext")
	procGetAwarenessFromDpiAwarenessContext = moduser32.NewProc("GetAwarenessFromDpiAwarenessContext")
	procSetProcessDPIAware                  = moduser32.NewProc("SetProcessDPIAware")
	procCreateWindowExW                     = moduser32.NewProc("CreateWindowExW")
	procDestroyWindow                       = moduser32.NewProc("DestroyWindow")
	procGetDC                               = moduser32.NewProc("GetDC")
	procReleaseDC                           = moduser32.NewProc("ReleaseDC")
	procGetSystemMetrics                    = moduser32.NewProc("GetSystemMetrics")
	procEnumDisplayDevicesW                 = moduser32.NewProc("EnumDisplayDevicesW")

	procSetProcessDpiAwareness = modshcore.NewProc("SetProcessDpiAwareness")

	procChoosePixelFormat   = modgdi32.NewProc("ChoosePixelFormat")
	procDescribePixelFormat = modgdi32.NewProc("DescribePixelFormat")
	procSetPixelFormat      = modgdi32.NewProc("SetPixelFormat")
)

type pixelFormatDescriptor struct {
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

type displayDeviceW struct {
	Cb           uint32
	DeviceName   [32]uint16
	DeviceString [128]uint16
	StateFlags   uint32
	DeviceID     [128]uint16
	DeviceKey    [128]uint16
}

func ensureCompatibleOpenGLPlatform(exePath string, beforeReexec func()) (Result, error) {
	var args []string
	if len(os.Args) > 1 {
		args = os.Args[1:]
	}
	return evaluateAndApply(exePath, runtimeDeps{
		probeGL:            probeWin32OpenGL21,
		adapterFingerprint: queryPrimaryAdapterFingerprint,
		beforeReexec:       beforeReexec,
		reexec:             defaultReexec,
		getenv:             os.Getenv,
		setenv:             os.Setenv,
		unsetenv:           os.Unsetenv,
		args:               args,
	})
}

func enablePerMonitorDPIV2() {
	if procSetProcessDpiAwarenessContext.Find() == nil {
		r1, _, _ := procSetProcessDpiAwarenessContext.Call(dpiAwarenessContextPerMonitorAwareV2)
		if r1 != 0 || currentThreadDPIAwareness() >= dpiAwarenessPerMonitorAware {
			return
		}
	}
	if procSetProcessDpiAwareness.Find() == nil {
		r1, _, _ := procSetProcessDpiAwareness.Call(processPerMonitorDPIAware)
		if r1 == 0 {
			return
		}
	}
	if procSetProcessDPIAware.Find() == nil {
		_, _, _ = procSetProcessDPIAware.Call()
	}
}

func currentThreadDPIAwareness() int {
	if procGetThreadDpiAwarenessContext.Find() != nil || procGetAwarenessFromDpiAwarenessContext.Find() != nil {
		return -1
	}
	ctx, _, _ := procGetThreadDpiAwarenessContext.Call()
	if ctx == 0 {
		return -1
	}
	awareness, _, _ := procGetAwarenessFromDpiAwarenessContext.Call(ctx)
	return int(int32(awareness))
}

func probeWin32OpenGL21() (bool, string, error) {
	enablePerMonitorDPIV2()

	if procCreateWindowExW.Find() != nil || procGetDC.Find() != nil {
		return false, "", fmt.Errorf("required user32 procedures unavailable")
	}

	className, _ := windows.UTF16PtrFromString("STATIC")
	winTitle, _ := windows.UTF16PtrFromString("")
	hwnd, _, callErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(winTitle)),
		0,
		0, 0, 1, 1,
		0, 0, 0, 0,
	)
	if hwnd == 0 {
		return false, "", fmt.Errorf("CreateWindowExW failed: %v", callErr)
	}
	defer procDestroyWindow.Call(hwnd)

	hdc, _, dcErr := procGetDC.Call(hwnd)
	if hdc == 0 {
		return false, "", fmt.Errorf("GetDC failed: %v", dcErr)
	}
	defer procReleaseDC.Call(hwnd, hdc)

	pfd := pixelFormatDescriptor{
		NSize:      uint16(unsafe.Sizeof(pixelFormatDescriptor{})),
		NVersion:   1,
		DwFlags:    pfdDrawToWindow | pfdSupportOpenGL | pfdDoubleBuffer,
		IPixelType: pfdTypeRGBA,
		CColorBits: 24,
		CDepthBits: 16,
		ILayerType: pfdMainPlane,
	}

	pf, _, _ := procChoosePixelFormat.Call(hdc, uintptr(unsafe.Pointer(&pfd)))
	if pf == 0 {
		return false, "GDI Generic", nil
	}

	var chosen pixelFormatDescriptor
	chosen.NSize = uint16(unsafe.Sizeof(chosen))
	_, _, _ = procDescribePixelFormat.Call(hdc, pf, unsafe.Sizeof(chosen), uintptr(unsafe.Pointer(&chosen)))

	okSet, _, _ := procSetPixelFormat.Call(hdc, pf, uintptr(unsafe.Pointer(&pfd)))
	if okSet == 0 {
		return false, "GDI Generic", nil
	}

	glMod, err := windows.LoadLibrary(openglDLLName)
	if err != nil {
		return false, "GDI Generic", err
	}
	defer func() {
		_ = windows.FreeLibrary(glMod)
	}()

	pWglCreate, err := windows.GetProcAddress(glMod, "wglCreateContext")
	if err != nil {
		return false, "GDI Generic", err
	}
	pWglMakeCurrent, err := windows.GetProcAddress(glMod, "wglMakeCurrent")
	if err != nil {
		return false, "GDI Generic", err
	}
	pWglDelete, err := windows.GetProcAddress(glMod, "wglDeleteContext")
	if err != nil {
		return false, "GDI Generic", err
	}
	pGlGetString, err := windows.GetProcAddress(glMod, "glGetString")
	if err != nil {
		return false, "GDI Generic", err
	}

	hglrc, _, _ := syscall.SyscallN(pWglCreate, hdc)
	if hglrc == 0 {
		return false, "GDI Generic", nil
	}
	defer func() {
		_, _, _ = syscall.SyscallN(pWglDelete, hglrc)
	}()

	made, _, _ := syscall.SyscallN(pWglMakeCurrent, hdc, hglrc)
	if made == 0 {
		return false, "GDI Generic", nil
	}
	defer func() {
		_, _, _ = syscall.SyscallN(pWglMakeCurrent, 0, 0)
	}()

	verPtr, _, _ := syscall.SyscallN(pGlGetString, glVersion)
	renPtr, _, _ := syscall.SyscallN(pGlGetString, glRenderer)

	version := strings.TrimSpace(GLString(verPtr))
	renderer := strings.TrimSpace(GLString(renPtr))
	if renderer == "" {
		renderer = "GDI Generic"
	}
	if strings.Contains(strings.ToLower(renderer), "gdi generic") {
		return false, renderer, nil
	}

	major, minor, ok := parseGLMajorMinor(version)
	if !ok || major < 2 || (major == 2 && minor < 1) {
		return false, renderer, nil
	}
	return true, renderer, nil
}

var copyGLString = windows.NewLazySystemDLL("kernel32.dll").NewProc("lstrcpynA")

// GLString copies a driver-owned, NUL-terminated ASCII value while its OpenGL
// context is current. The native copy stops at the terminator or 256 bytes.
func GLString(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	var buf [257]byte
	if ok, _, _ := copyGLString.Call(uintptr(unsafe.Pointer(&buf[0])), ptr, uintptr(len(buf))); ok == 0 {
		return ""
	}
	return windows.ByteSliceToString(buf[:])
}

func queryPrimaryAdapterFingerprint() string {
	enablePerMonitorDPIV2()

	rdp := false
	if procGetSystemMetrics.Find() == nil {
		r1, _, _ := procGetSystemMetrics.Call(smRemoteSession)
		rdp = r1 != 0
	}

	var deviceID, deviceString string
	if procEnumDisplayDevicesW.Find() == nil {
		for idx := uint32(0); idx < 32; idx++ {
			var dd displayDeviceW
			dd.Cb = uint32(unsafe.Sizeof(dd))
			r1, _, _ := procEnumDisplayDevicesW.Call(0, uintptr(idx), uintptr(unsafe.Pointer(&dd)), 0)
			if r1 == 0 {
				break
			}
			if dd.StateFlags&displayDeviceActive == 0 {
				continue
			}
			id := strings.TrimSpace(syscall.UTF16ToString(dd.DeviceID[:]))
			desc := strings.TrimSpace(syscall.UTF16ToString(dd.DeviceString[:]))
			if dd.StateFlags&displayDevicePrimaryDevice != 0 {
				deviceID = id
				deviceString = desc
				break
			}
			if deviceID == "" && deviceString == "" {
				deviceID = id
				deviceString = desc
			}
		}
	}

	return fmt.Sprintf("rdp=%t|id=%s|str=%s", rdp, deviceID, deviceString)
}

func defaultReexec(exePath string, args []string, extraEnv map[string]string) error {
	cmd := exec.Command(exePath, args...)
	if wd, err := os.Getwd(); err == nil {
		cmd.Dir = wd
	}
	cmd.Env = mergeEnvCaseInsensitive(syscall.Environ(), extraEnv)
	return cmd.Start()
}
