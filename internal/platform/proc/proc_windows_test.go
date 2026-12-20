package proc

import (
	"golang.org/x/sys/windows"
	"path/filepath"
	"testing"
)

func TestReadSystemFileVersion(t *testing.T) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	v, err := ReadAppVersion(filepath.Join(dir, "kernel32.dll"))
	if err != nil || v == "" {
		t.Fatalf("version %q: %v", v, err)
	}
}
