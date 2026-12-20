package glfallback

import (
	"runtime"
	"strings"
	"testing"
	"unsafe"
)

func TestGLString(t *testing.T) {
	for _, s := range []string{"", "OpenGL 3.0", strings.Repeat("x", 300)} {
		raw := append([]byte(s), 0)
		var pin runtime.Pinner
		pin.Pin(&raw[0])
		got := GLString(uintptr(unsafe.Pointer(&raw[0])))
		pin.Unpin()
		if got != s[:min(len(s), 256)] {
			t.Errorf("got length %d for input %d", len(got), len(s))
		}
	}
}
