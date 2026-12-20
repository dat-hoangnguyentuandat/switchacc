//go:build windows

package webui

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2"
	"switchacc/internal/core/storage"
)

var (
	dwmapi                  = syscall.NewLazyDLL("dwmapi.dll")
	procDwmSetWindowAttr    = dwmapi.NewProc("DwmSetWindowAttribute")
	user32                  = syscall.NewLazyDLL("user32.dll")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
)

const (
	dwmwaUseImmersiveDarkMode = 20
	hwndTopmost               = ^uintptr(0)     // (HWND)-1
	hwndNoTopmost             = ^uintptr(1)     // (HWND)-2
	swpNoSize                 = 0x0001
	swpNoMove                 = 0x0002
	swpNoActivate             = 0x0010
)

func setDarkTitlebar(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	var dark int32 = 1
	_, _, _ = procDwmSetWindowAttr.Call(
		hwnd,
		dwmwaUseImmersiveDarkMode,
		uintptr(unsafe.Pointer(&dark)),
		unsafe.Sizeof(dark),
	)
}

func setAlwaysOnTop(hwnd uintptr, onTop bool) {
	if hwnd == 0 {
		return
	}
	insertAfter := hwndNoTopmost
	if onTop {
		insertAfter = hwndTopmost
	}
	_, _, _ = procSetWindowPos.Call(hwnd, insertAfter, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
}

// Run starts the local HTTP bridge and opens the native Windows Edge WebView2 window.
func Run() error {
	backend := NewBackend()
	defer backend.Close()

	url, err := backend.StartHTTP()
	if err != nil {
		return fmt.Errorf("start local UI server: %w", err)
	}

	wvDataDir := filepath.Join(storage.ResolveAppDataDir(), "webview2")
	_ = os.MkdirAll(wvDataDir, 0o755)
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  wvDataDir,
		WindowOptions: webview2.WindowOptions{
			Title:  "switchacc",
			Width:  1360,
			Height: 860,
			IconId: 1,
			Center: true,
		},
	})
	if w == nil {
		return fmt.Errorf("failed to initialize WebView2 runtime (ensure Microsoft Edge WebView2 is installed)")
	}
	defer w.Destroy()

	hwnd := uintptr(w.Window())
	setDarkTitlebar(hwnd)
	if backend.prefsDTO().AlwaysOnTop {
		setAlwaysOnTop(hwnd, true)
	}
	backend.onAlwaysTop = func(onTop bool) {
		w.Dispatch(func() {
			setAlwaysOnTop(hwnd, onTop)
		})
	}

	w.SetSize(1360, 860, webview2.HintNone)
	if tab := os.Getenv("SWITCHACC_INITIAL_TAB"); tab != "" {
		url = url + "?tab=" + tab
		if sub := os.Getenv("SWITCHACC_INITIAL_SUB"); sub != "" {
			url = url + "&sub=" + sub
		}
	}
	w.Navigate(url)
	w.Run()
	return nil
}
