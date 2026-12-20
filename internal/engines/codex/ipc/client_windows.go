//go:build windows

package ipc

import (
	"io"
	"os"
)

const CodexIPCPipePath = `\\.\pipe\codex-ipc`

func DialPipe() (io.ReadWriteCloser, error) {
	return os.OpenFile(CodexIPCPipePath, os.O_RDWR, 0)
}
