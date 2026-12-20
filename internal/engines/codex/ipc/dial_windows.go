//go:build windows

package ipc

import (
	"context"
	"io"
)

func init() {
	defaultPipeDialer = func(_ context.Context) (io.ReadWriteCloser, error) {
		return DialPipe()
	}
}
