//go:build windows

package tray

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	trayWndClassName = "switchaccTrayWndClass"

	wmNull          = 0x0000
	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmContextMenu   = 0x007B
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmApp           = 0x8000

	wmTrayCallback  = wmApp + 1
	wmTrayCmd       = wmApp + 2
	wmTrayUpdateTip = wmApp + 3

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString       = 0x00000000
	tpmLeftAlign   = 0x0000
	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020
	tpmNoNotify    = 0x0080
	tpmReturnCmd   = 0x0100

	smCxSmIcon     = 49
	smCySmIcon     = 50
	imageIcon      = 1
	lrDefaultColor = 0x00000000
	idiApplication = 32512

	menuIDOpen = 1001
	menuIDExit = 1002

	trayStartupTimeout = 3 * time.Second
	trayCmdTimeout     = 2 * time.Second
)

var (
	modkernel32 = windows.NewLazySystemDLL("kernel32.dll")
	moduser32   = windows.NewLazySystemDLL("user32.dll")
	modshell32  = windows.NewLazySystemDLL("shell32.dll")

	procGetModuleHandleW            = modkernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW            = moduser32.NewProc("RegisterClassExW")
	procCreateWindowExW             = moduser32.NewProc("CreateWindowExW")
	procDestroyWindow               = moduser32.NewProc("DestroyWindow")
	procDefWindowProcW              = moduser32.NewProc("DefWindowProcW")
	procGetMessageW                 = moduser32.NewProc("GetMessageW")
	procTranslateMessage            = moduser32.NewProc("TranslateMessage")
	procDispatchMessageW            = moduser32.NewProc("DispatchMessageW")
	procPostMessageW                = moduser32.NewProc("PostMessageW")
	procPostQuitMessage             = moduser32.NewProc("PostQuitMessage")
	procRegisterWindowMessageW      = moduser32.NewProc("RegisterWindowMessageW")
	procGetSystemMetrics            = moduser32.NewProc("GetSystemMetrics")
	procLoadImageW                  = moduser32.NewProc("LoadImageW")
	procLoadIconW                   = moduser32.NewProc("LoadIconW")
	procDestroyIcon                 = moduser32.NewProc("DestroyIcon")
	procLookupIconIdFromDirectoryEx = moduser32.NewProc("LookupIconIdFromDirectoryEx")
	procCreateIconFromResourceEx    = moduser32.NewProc("CreateIconFromResourceEx")
	procCreatePopupMenu             = moduser32.NewProc("CreatePopupMenu")
	procAppendMenuW                 = moduser32.NewProc("AppendMenuW")
	procTrackPopupMenuEx            = moduser32.NewProc("TrackPopupMenuEx")
	procDestroyMenu                 = moduser32.NewProc("DestroyMenu")
	procEndMenu                     = moduser32.NewProc("EndMenu")
	procGetCursorPos                = moduser32.NewProc("GetCursorPos")
	procSetForegroundWindow         = moduser32.NewProc("SetForegroundWindow")

	procShellNotifyIconW = modshell32.NewProc("Shell_NotifyIconW")
)

var (
	winTrayWndProcOnce sync.Once
	winTrayWndProcPtr  uintptr
	trayControllers    sync.Map // map[uintptr]*winTrayController
)

func init() {
	platformControllerFactory = newPlatformController
}

type trayCmdKind int

const (
	trayCmdShow trayCmdKind = iota + 1
	trayCmdHide
	trayCmdClose
)

type trayWinCmd struct {
	kind  trayCmdKind
	errCh chan error
}

type winWndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type winPoint struct {
	X int32
	Y int32
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

type winNotifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     uintptr
}

type winTrayController struct {
	opMu             sync.Mutex
	labelMu          sync.RWMutex
	labels           Labels
	cfg              Config
	started          bool
	closed           atomic.Bool
	visible          atomic.Bool
	menuOpen         atomic.Bool
	hwnd             uintptr
	hwndAtomic       atomic.Uintptr
	hIcon            uintptr
	ownsIcon         bool
	wmTaskbarCreated uint32
	cmdCh            chan trayWinCmd
	doneCh           chan struct{}
}

func newPlatformController(cfg Config) Controller {
	labels := normalizeLabels(Labels{
		Tooltip:   cfg.Tooltip,
		OpenLabel: cfg.OpenLabel,
		ExitLabel: cfg.ExitLabel,
	})
	return &winTrayController{
		labels: labels,
		cfg:    cfg,
		cmdCh:  make(chan trayWinCmd, 16),
	}
}

func (c *winTrayController) ensureStarted() error {
	if c.closed.Load() {
		return ErrUnavailable
	}
	if c.started {
		return nil
	}

	winTrayWndProcOnce.Do(func() {
		winTrayWndProcPtr = syscall.NewCallback(winTrayWndProc)
	})

	readyCh := make(chan error, 1)
	c.doneCh = make(chan struct{})
	go c.runMessageLoop(readyCh)

	timer := time.NewTimer(trayStartupTimeout)
	defer timer.Stop()

	select {
	case err := <-readyCh:
		if err != nil {
			return err
		}
		c.started = true
		return nil
	case <-timer.C:
		return fmt.Errorf("%w: tray message loop startup timed out", ErrUnavailable)
	}
}

func (c *winTrayController) runMessageLoop(readyCh chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(c.doneCh)

	hInst, _, _ := procGetModuleHandleW.Call(0)
	classNamePtr, err := windows.UTF16PtrFromString(trayWndClassName)
	if err != nil {
		readyCh <- fmt.Errorf("%w: %v", ErrUnavailable, err)
		return
	}

	wc := winWndClassExW{
		CbSize:        uint32(unsafe.Sizeof(winWndClassExW{})),
		LpfnWndProc:   winTrayWndProcPtr,
		HInstance:     hInst,
		LpszClassName: classNamePtr,
	}
	atom, _, regErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 && !errors.Is(regErr, windows.ERROR_CLASS_ALREADY_EXISTS) {
		readyCh <- fmt.Errorf("%w: RegisterClassExW failed: %v", ErrUnavailable, regErr)
		return
	}

	hwnd, _, createErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(classNamePtr)),
		uintptr(unsafe.Pointer(classNamePtr)),
		0,
		0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		readyCh <- fmt.Errorf("%w: CreateWindowExW failed: %v", ErrUnavailable, createErr)
		return
	}

	c.hwnd = hwnd
	c.hwndAtomic.Store(hwnd)
	trayControllers.Store(hwnd, c)
	defer func() {
		trayControllers.Delete(hwnd)
		c.hwndAtomic.Store(0)
		if c.ownsIcon && c.hIcon != 0 {
			_, _, _ = procDestroyIcon.Call(c.hIcon)
			c.hIcon = 0
			c.ownsIcon = false
		}
	}()

	if tbPtr, err := windows.UTF16PtrFromString("TaskbarCreated"); err == nil {
		msgID, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(tbPtr)))
		c.wmTaskbarCreated = uint32(msgID)
	}

	c.hIcon, c.ownsIcon = loadTrayIconHandle(hInst, c.cfg.IconICO)
	readyCh <- nil

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func loadTrayIconHandle(hInstance uintptr, icoBytes []byte) (uintptr, bool) {
	cx, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	cy, _, _ := procGetSystemMetrics.Call(smCySmIcon)
	w := int(cx)
	h := int(cy)
	if w <= 0 {
		w = 16
	}
	if h <= 0 {
		h = 16
	}

	if hInstance != 0 {
		hIcon, _, _ := procLoadImageW.Call(hInstance, 1, imageIcon, uintptr(w), uintptr(h), lrDefaultColor)
		if hIcon != 0 {
			return hIcon, true
		}
	}

	if len(icoBytes) > 0 {
		if hIcon := createIconFromICOBytes(icoBytes, w, h); hIcon != 0 {
			return hIcon, true
		}
	}

	fallback, _, _ := procLoadIconW.Call(0, idiApplication)
	return fallback, false
}

func createIconFromICOBytes(data []byte, width, height int) uintptr {
	entries, err := parseICODirectory(data)
	if err != nil || len(entries) == 0 {
		return 0
	}

	var chosen icoDirEntry
	found := false

	grpDir := buildGroupIconDir(entries)
	if procLookupIconIdFromDirectoryEx.Find() == nil && len(grpDir) > 0 {
		id, _, _ := procLookupIconIdFromDirectoryEx.Call(
			uintptr(unsafe.Pointer(&grpDir[0])),
			1,
			uintptr(width),
			uintptr(height),
			lrDefaultColor,
		)
		idx := int(int32(id)) - 1
		if idx >= 0 && idx < len(entries) {
			chosen = entries[idx]
			found = true
		}
	}

	if !found {
		chosen = selectBestICOEntry(entries, width, height)
	}

	if procCreateIconFromResourceEx.Find() != nil {
		return 0
	}
	imgBytes := data[chosen.Offset : chosen.Offset+chosen.Size]
	if len(imgBytes) == 0 {
		return 0
	}

	hIcon, _, _ := procCreateIconFromResourceEx.Call(
		uintptr(unsafe.Pointer(&imgBytes[0])),
		uintptr(len(imgBytes)),
		1,
		0x00030000,
		uintptr(width),
		uintptr(height),
		lrDefaultColor,
	)
	return hIcon
}

func (c *winTrayController) Show() error {
	c.opMu.Lock()
	defer c.opMu.Unlock()

	if c.closed.Load() {
		return ErrUnavailable
	}
	if err := c.ensureStarted(); err != nil {
		return err
	}
	return c.sendCmdLocked(trayCmdShow)
}

func (c *winTrayController) Hide() {
	c.opMu.Lock()
	defer c.opMu.Unlock()

	if !c.started || c.closed.Load() {
		return
	}
	if hwnd := c.hwndAtomic.Load(); hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmNull, 0, 0)
	}
	_ = c.sendCmdLocked(trayCmdHide)
}

func (c *winTrayController) SetLabels(labels Labels) {
	normalized := normalizeLabels(labels)
	c.labelMu.Lock()
	c.labels = normalized
	c.labelMu.Unlock()

	if hwnd := c.hwndAtomic.Load(); hwnd != 0 && c.visible.Load() {
		_, _, _ = procPostMessageW.Call(hwnd, wmTrayUpdateTip, 0, 0)
	}
}

func (c *winTrayController) Visible() bool {
	return c.visible.Load()
}

func (c *winTrayController) Close() {
	c.opMu.Lock()
	defer c.opMu.Unlock()

	if c.closed.Swap(true) {
		return
	}
	if !c.started {
		return
	}

	hwnd := c.hwndAtomic.Load()
	if hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmNull, 0, 0)
	}

	errCh := make(chan error, 1)
	select {
	case c.cmdCh <- trayWinCmd{kind: trayCmdClose, errCh: errCh}:
	default:
	}
	if hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmTrayCmd, 0, 0)
	}

	if c.doneCh != nil {
		timer := time.NewTimer(trayCmdTimeout)
		defer timer.Stop()
		select {
		case <-c.doneCh:
		case <-timer.C:
		}
	}
	c.visible.Store(false)
}

func (c *winTrayController) sendCmdLocked(kind trayCmdKind) error {
	if c.closed.Load() {
		return ErrUnavailable
	}
	hwnd := c.hwndAtomic.Load()
	if hwnd == 0 {
		return ErrUnavailable
	}

	errCh := make(chan error, 1)
	cmd := trayWinCmd{kind: kind, errCh: errCh}

	sendTimer := time.NewTimer(trayCmdTimeout)
	select {
	case c.cmdCh <- cmd:
		sendTimer.Stop()
	case <-c.doneCh:
		sendTimer.Stop()
		return ErrUnavailable
	case <-sendTimer.C:
		return fmt.Errorf("%w: command queue full", ErrUnavailable)
	}

	_, _, _ = procPostMessageW.Call(hwnd, wmTrayCmd, 0, 0)

	waitTimer := time.NewTimer(trayCmdTimeout)
	defer waitTimer.Stop()
	select {
	case err := <-errCh:
		return err
	case <-c.doneCh:
		return ErrUnavailable
	case <-waitTimer.C:
		return fmt.Errorf("%w: tray command timed out", ErrUnavailable)
	}
}

func (c *winTrayController) snapshotLabels() Labels {
	c.labelMu.RLock()
	l := c.labels
	c.labelMu.RUnlock()
	return l
}

func (c *winTrayController) buildNotifyIconData(flags uint32) winNotifyIconDataW {
	nid := winNotifyIconDataW{
		CbSize:           uint32(unsafe.Sizeof(winNotifyIconDataW{})),
		HWnd:             c.hwnd,
		UID:              1,
		UFlags:           flags,
		UCallbackMessage: wmTrayCallback,
		HIcon:            c.hIcon,
	}
	if flags&nifTip != 0 {
		labels := c.snapshotLabels()
		copyUTF16Tip(&nid.SzTip, labels.Tooltip)
	}
	return nid
}

func copyUTF16Tip(dst *[128]uint16, s string) {
	encoded := utf16.Encode([]rune(s))
	maxLen := len(dst) - 1
	if len(encoded) > maxLen {
		encoded = encoded[:maxLen]
	}
	copy(dst[:], encoded)
	dst[len(encoded)] = 0
}

func (c *winTrayController) addOrUpdateIconOnThread() error {
	nid := c.buildNotifyIconData(nifMessage | nifIcon | nifTip)
	if c.visible.Load() {
		r1, _, _ := procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
		if r1 != 0 {
			return nil
		}
	}
	r1, _, callErr := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	if r1 == 0 {
		return fmt.Errorf("%w: Shell_NotifyIconW(NIM_ADD) failed: %v", ErrUnavailable, callErr)
	}
	c.visible.Store(true)
	return nil
}

func (c *winTrayController) updateTipOnThread() {
	if !c.visible.Load() {
		return
	}
	nid := c.buildNotifyIconData(nifTip)
	_, _, _ = procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (c *winTrayController) deleteIconOnThread() {
	if !c.visible.Swap(false) {
		return
	}
	nid := c.buildNotifyIconData(0)
	_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func (c *winTrayController) drainCommandsOnThread() {
	for {
		select {
		case cmd := <-c.cmdCh:
			switch cmd.kind {
			case trayCmdShow:
				err := c.addOrUpdateIconOnThread()
				if cmd.errCh != nil {
					cmd.errCh <- err
				}
			case trayCmdHide:
				_, _, _ = procEndMenu.Call()
				c.deleteIconOnThread()
				if cmd.errCh != nil {
					cmd.errCh <- nil
				}
			case trayCmdClose:
				_, _, _ = procEndMenu.Call()
				c.deleteIconOnThread()
				if cmd.errCh != nil {
					cmd.errCh <- nil
				}
				if c.hwnd != 0 {
					_, _, _ = procDestroyWindow.Call(c.hwnd)
				}
				return
			}
		default:
			return
		}
	}
}

func (c *winTrayController) showContextMenu() {
	if !c.menuOpen.CompareAndSwap(false, true) {
		return
	}
	defer c.menuOpen.Store(false)

	labels := c.snapshotLabels()
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	openPtr, _ := windows.UTF16PtrFromString(labels.OpenLabel)
	exitPtr, _ := windows.UTF16PtrFromString(labels.ExitLabel)

	_, _, _ = procAppendMenuW.Call(hMenu, mfString, menuIDOpen, uintptr(unsafe.Pointer(openPtr)))
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, menuIDExit, uintptr(unsafe.Pointer(exitPtr)))

	var pt winPoint
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(c.hwnd)

	cmdID, _, _ := procTrackPopupMenuEx.Call(
		hMenu,
		tpmReturnCmd|tpmNoNotify|tpmRightButton|tpmBottomAlign|tpmLeftAlign,
		uintptr(pt.X),
		uintptr(pt.Y),
		c.hwnd,
		0,
	)
	_, _, _ = procPostMessageW.Call(c.hwnd, wmNull, 0, 0)

	switch cmdID {
	case menuIDOpen:
		if c.cfg.OnRestore != nil {
			go c.cfg.OnRestore()
		}
	case menuIDExit:
		if c.cfg.OnExit != nil {
			go c.cfg.OnExit()
		}
	}
}

func winTrayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if v, ok := trayControllers.Load(hwnd); ok {
		if ctrl, ok := v.(*winTrayController); ok && ctrl != nil {
			return ctrl.wndProc(hwnd, msg, wParam, lParam)
		}
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func (c *winTrayController) wndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if c.wmTaskbarCreated != 0 && msg == c.wmTaskbarCreated {
		if c.visible.Load() {
			nid := c.buildNotifyIconData(nifMessage | nifIcon | nifTip)
			_, _, _ = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
		}
		return 0
	}

	switch msg {
	case wmTrayCmd:
		c.drainCommandsOnThread()
		return 0
	case wmTrayUpdateTip:
		c.updateTipOnThread()
		return 0
	case wmTrayCallback:
		event := uint32(lParam & 0xffff)
		switch event {
		case wmLButtonUp, wmLButtonDblClk:
			if c.cfg.OnRestore != nil {
				go c.cfg.OnRestore()
			}
		case wmRButtonUp, wmContextMenu:
			c.showContextMenu()
		}
		return 0
	case wmClose:
		c.deleteIconOnThread()
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		c.deleteIconOnThread()
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}

	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}
