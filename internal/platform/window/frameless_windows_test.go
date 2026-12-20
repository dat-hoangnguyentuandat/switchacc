package window

import (
	"runtime"
	"testing"
	"unsafe"
)

func TestNativeClientRect(t *testing.T) {
	rects := &[3]Rect{{}, {Top: 9}, {Left: 5}}
	want := Rect{Left: -10, Top: 20, Right: 800, Bottom: 600}
	var pin runtime.Pinner
	pin.Pin(rects)
	defer pin.Unpin()
	setClientRect(uintptr(unsafe.Pointer(rects)), want)
	if rects[0] != want || rects[1].Top != 9 || rects[2].Left != 5 {
		t.Fatal(rects)
	}
}
