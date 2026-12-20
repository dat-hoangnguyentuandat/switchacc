//go:build windows

package broker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type pipeAddr string

func (a pipeAddr) Network() string { return "winpipe" }
func (a pipeAddr) String() string  { return string(a) }

type winPipeListener struct {
	addr       string
	sd         *windows.SECURITY_DESCRIPTOR
	closeEvent windows.Handle
	mu         sync.Mutex
	closed     bool
	nextHandle windows.Handle
	activePipe windows.Handle
}

type winPipeConn struct {
	addr          string
	h             windows.Handle
	closeEvent    windows.Handle
	closed        atomic.Bool
	readDeadline  atomic.Int64
	writeDeadline atomic.Int64
	refMu         sync.Mutex
	refs          int
	handleClosed  bool
}

func buildCurrentUserPipeSDDL() (string, error) {
	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", fmt.Errorf("query current process token SID: %w", err)
	}
	return "D:P(A;;GA;;;" + tu.User.Sid.String() + ")", nil
}

func createSecuredNamedPipeInstance(addr string, sd *windows.SECURITY_DESCRIPTOR, firstInstance bool) (windows.Handle, error) {
	namePtr, err := windows.UTF16PtrFromString(addr)
	if err != nil {
		return windows.InvalidHandle, err
	}
	openMode := uint32(windows.PIPE_ACCESS_DUPLEX | windows.FILE_FLAG_OVERLAPPED)
	if firstInstance {
		openMode |= windows.FILE_FLAG_FIRST_PIPE_INSTANCE
	}
	pipeMode := uint32(windows.PIPE_TYPE_BYTE | windows.PIPE_READMODE_BYTE | windows.PIPE_WAIT | windows.PIPE_REJECT_REMOTE_CLIENTS)
	sa := windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}
	return windows.CreateNamedPipe(
		namePtr,
		openMode,
		pipeMode,
		windows.PIPE_UNLIMITED_INSTANCES,
		64*1024,
		64*1024,
		0,
		&sa,
	)
}

// ListenControl opens a current-user-restricted Windows named pipe listener at addr.
func ListenControl(addr string) (net.Listener, func() error, error) {
	addr = strings.TrimSpace(addr)
	if !strings.HasPrefix(strings.ToLower(addr), `\\.\pipe\`) {
		return nil, nil, fmt.Errorf("invalid windows named pipe address %q", addr)
	}

	sddl, err := buildCurrentUserPipeSDDL()
	if err != nil {
		return nil, nil, err
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil, nil, fmt.Errorf("build pipe security descriptor: %w", err)
	}

	var firstHandle windows.Handle
	var createErr error
	for attempt := 0; attempt < 20; attempt++ {
		if attempt > 0 {
			time.Sleep(50 * time.Millisecond)
		}
		firstHandle, createErr = createSecuredNamedPipeInstance(addr, sd, true)
		if createErr == nil {
			break
		}
		if !errors.Is(createErr, windows.ERROR_ACCESS_DENIED) {
			break
		}
	}
	if createErr != nil {
		return nil, nil, fmt.Errorf("create named pipe %q: %w", addr, createErr)
	}

	closeEv, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(firstHandle)
		return nil, nil, fmt.Errorf("create listener close event: %w", err)
	}

	ln := &winPipeListener{
		addr:       addr,
		sd:         sd,
		closeEvent: closeEv,
		nextHandle: firstHandle,
	}

	var closeOnce sync.Once
	var closeErr error
	cleanup := func() error {
		closeOnce.Do(func() {
			closeErr = ln.Close()
		})
		return closeErr
	}
	return ln, cleanup, nil
}

func (l *winPipeListener) Accept() (net.Conn, error) {
	for {
		l.mu.Lock()
		if l.closed {
			l.mu.Unlock()
			return nil, net.ErrClosed
		}
		h := l.nextHandle
		l.nextHandle = 0
		if h == 0 || h == windows.InvalidHandle {
			var err error
			h, err = createSecuredNamedPipeInstance(l.addr, l.sd, false)
			if err != nil {
				l.mu.Unlock()
				return nil, err
			}
		}
		l.activePipe = h
		closeEv := l.closeEvent
		l.mu.Unlock()

		clearActive := func() {
			l.mu.Lock()
			if l.activePipe == h {
				l.activePipe = 0
			}
			l.mu.Unlock()
		}

		ev, err := windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			clearActive()
			_ = windows.CloseHandle(h)
			return nil, err
		}

		var ov windows.Overlapped
		ov.HEvent = ev
		var pinner runtime.Pinner
		pinner.Pin(&ov)

		err = windows.ConnectNamedPipe(h, &ov)
		connected := false
		if err == nil || errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
			connected = true
		} else if errors.Is(err, windows.ERROR_IO_PENDING) {
			handles := [2]windows.Handle{ev, closeEv}
			waitRes, waitErr := windows.WaitForMultipleObjects(handles[:], false, windows.INFINITE)
			switch waitRes {
			case windows.WAIT_OBJECT_0:
				var transferred uint32
				ovErr := windows.GetOverlappedResult(h, &ov, &transferred, false)
				if ovErr == nil || errors.Is(ovErr, windows.ERROR_PIPE_CONNECTED) {
					connected = true
				} else if errors.Is(ovErr, windows.ERROR_NO_DATA) {
					pinner.Unpin()
					_ = windows.CloseHandle(ev)
					clearActive()
					_ = windows.CloseHandle(h)
					continue
				} else {
					err = ovErr
				}
			case windows.WAIT_OBJECT_0 + 1:
				_ = windows.CancelIoEx(h, &ov)
				var transferred uint32
				_ = windows.GetOverlappedResult(h, &ov, &transferred, true)
				pinner.Unpin()
				_ = windows.CloseHandle(ev)
				clearActive()
				_ = windows.CloseHandle(h)
				return nil, net.ErrClosed
			default:
				_ = windows.CancelIoEx(h, &ov)
				var transferred uint32
				_ = windows.GetOverlappedResult(h, &ov, &transferred, true)
				err = waitErr
			}
		}

		pinner.Unpin()
		_ = windows.CloseHandle(ev)
		clearActive()

		if !connected {
			_ = windows.CloseHandle(h)
			if l.isClosed() {
				return nil, net.ErrClosed
			}
			return nil, err
		}

		l.mu.Lock()
		if !l.closed && (l.nextHandle == 0 || l.nextHandle == windows.InvalidHandle) {
			if nextH, nextErr := createSecuredNamedPipeInstance(l.addr, l.sd, false); nextErr == nil {
				l.nextHandle = nextH
			}
		}
		l.mu.Unlock()

		return newWinPipeConn(l.addr, h)
	}
}

func (l *winPipeListener) isClosed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closed
}

func (l *winPipeListener) Close() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	closeEv := l.closeEvent
	active := l.activePipe
	next := l.nextHandle
	l.nextHandle = 0
	l.mu.Unlock()

	if closeEv != 0 && closeEv != windows.InvalidHandle {
		_ = windows.SetEvent(closeEv)
	}
	if active != 0 && active != windows.InvalidHandle {
		_ = windows.CancelIoEx(active, nil)
	}
	if next != 0 && next != windows.InvalidHandle {
		_ = windows.CloseHandle(next)
	}
	return nil
}

func (l *winPipeListener) Addr() net.Addr {
	return pipeAddr(l.addr)
}

// DialControl connects to a Windows named pipe at addr with context cancellation support.
func DialControl(ctx context.Context, addr string) (net.Conn, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	addr = strings.TrimSpace(addr)
	if !strings.HasPrefix(strings.ToLower(addr), `\\.\pipe\`) {
		return nil, fmt.Errorf("invalid windows named pipe address %q", addr)
	}
	namePtr, err := windows.UTF16PtrFromString(addr)
	if err != nil {
		return nil, err
	}

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		h, err := windows.CreateFile(
			namePtr,
			windows.GENERIC_READ|windows.GENERIC_WRITE,
			0,
			nil,
			windows.OPEN_EXISTING,
			windows.FILE_FLAG_OVERLAPPED,
			0,
		)
		if err == nil {
			return newWinPipeConn(addr, h)
		}
		if !errors.Is(err, windows.ERROR_PIPE_BUSY) {
			return nil, err
		}
		timer := time.NewTimer(25 * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		}
	}
}

func newWinPipeConn(addr string, h windows.Handle) (*winPipeConn, error) {
	closeEv, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(h)
		return nil, err
	}
	return &winPipeConn{
		addr:       addr,
		h:          h,
		closeEvent: closeEv,
		refs:       1,
	}, nil
}

func (c *winPipeConn) acquire() (windows.Handle, windows.Handle, bool) {
	c.refMu.Lock()
	defer c.refMu.Unlock()
	if c.closed.Load() || c.handleClosed || c.refs <= 0 {
		return 0, 0, false
	}
	c.refs++
	return c.h, c.closeEvent, true
}

func (c *winPipeConn) release() {
	c.refMu.Lock()
	c.refs--
	var closeH, closeEv windows.Handle
	if c.refs == 0 && !c.handleClosed {
		c.handleClosed = true
		closeH = c.h
		closeEv = c.closeEvent
	}
	c.refMu.Unlock()

	if closeH != 0 && closeH != windows.InvalidHandle {
		_ = windows.CloseHandle(closeH)
	}
	if closeEv != 0 && closeEv != windows.InvalidHandle {
		_ = windows.CloseHandle(closeEv)
	}
}

func waitTimeoutMillis(deadlineNano int64) (uint32, bool) {
	if deadlineNano == 0 {
		return windows.INFINITE, false
	}
	rem := time.Until(time.Unix(0, deadlineNano))
	if rem <= 0 {
		return 0, true
	}
	ms := rem.Milliseconds()
	if ms <= 0 {
		ms = 1
	}
	if ms >= int64(windows.INFINITE) {
		return windows.INFINITE - 1, false
	}
	return uint32(ms), false
}

func (c *winPipeConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	h, closeEv, ok := c.acquire()
	if !ok {
		return 0, net.ErrClosed
	}
	defer c.release()

	timeoutMS, expired := waitTimeoutMillis(c.readDeadline.Load())
	if expired {
		return 0, os.ErrDeadlineExceeded
	}

	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)

	var ov windows.Overlapped
	ov.HEvent = ev
	var pinner runtime.Pinner
	pinner.Pin(&ov)
	pinner.Pin(&p[0])
	defer pinner.Unpin()

	var n uint32
	err = windows.ReadFile(h, p, &n, &ov)
	if err == nil {
		if n == 0 {
			return 0, io.EOF
		}
		return int(n), nil
	}
	if errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED) {
		return 0, io.EOF
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		if c.closed.Load() {
			return 0, net.ErrClosed
		}
		return 0, err
	}

	handles := [2]windows.Handle{ev, closeEv}
	waitRes, waitErr := windows.WaitForMultipleObjects(handles[:], false, timeoutMS)
	switch waitRes {
	case windows.WAIT_OBJECT_0:
		ovErr := windows.GetOverlappedResult(h, &ov, &n, false)
		if ovErr == nil {
			if n == 0 {
				return 0, io.EOF
			}
			return int(n), nil
		}
		if errors.Is(ovErr, windows.ERROR_BROKEN_PIPE) ||
			errors.Is(ovErr, windows.ERROR_PIPE_NOT_CONNECTED) ||
			errors.Is(ovErr, windows.ERROR_HANDLE_EOF) {
			return int(n), io.EOF
		}
		if c.closed.Load() || errors.Is(ovErr, windows.ERROR_OPERATION_ABORTED) {
			return int(n), net.ErrClosed
		}
		return int(n), ovErr
	case windows.WAIT_OBJECT_0 + 1:
		_ = windows.CancelIoEx(h, &ov)
		_ = windows.GetOverlappedResult(h, &ov, &n, true)
		return 0, net.ErrClosed
	case uint32(windows.WAIT_TIMEOUT):
		_ = windows.CancelIoEx(h, &ov)
		_ = windows.GetOverlappedResult(h, &ov, &n, true)
		return 0, os.ErrDeadlineExceeded
	default:
		_ = windows.CancelIoEx(h, &ov)
		_ = windows.GetOverlappedResult(h, &ov, &n, true)
		if waitErr != nil {
			return 0, waitErr
		}
		return 0, net.ErrClosed
	}
}

func (c *winPipeConn) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	h, closeEv, ok := c.acquire()
	if !ok {
		return 0, net.ErrClosed
	}
	defer c.release()

	if _, expired := waitTimeoutMillis(c.writeDeadline.Load()); expired {
		return 0, os.ErrDeadlineExceeded
	}

	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)

	var ov windows.Overlapped
	ov.HEvent = ev
	var pinner runtime.Pinner
	pinner.Pin(&ov)
	pinner.Pin(&p[0])
	defer pinner.Unpin()

	total := 0
	for total < len(p) {
		timeoutMS, expired := waitTimeoutMillis(c.writeDeadline.Load())
		if expired {
			return total, os.ErrDeadlineExceeded
		}
		_ = windows.ResetEvent(ev)
		ov = windows.Overlapped{HEvent: ev}

		var n uint32
		err = windows.WriteFile(h, p[total:], &n, &ov)
		if err == nil {
			total += int(n)
			continue
		}
		if !errors.Is(err, windows.ERROR_IO_PENDING) {
			if c.closed.Load() {
				return total, net.ErrClosed
			}
			return total, err
		}

		handles := [2]windows.Handle{ev, closeEv}
		waitRes, waitErr := windows.WaitForMultipleObjects(handles[:], false, timeoutMS)
		switch waitRes {
		case windows.WAIT_OBJECT_0:
			ovErr := windows.GetOverlappedResult(h, &ov, &n, false)
			if ovErr != nil {
				if c.closed.Load() || errors.Is(ovErr, windows.ERROR_OPERATION_ABORTED) {
					return total, net.ErrClosed
				}
				return total, ovErr
			}
			total += int(n)
		case windows.WAIT_OBJECT_0 + 1:
			_ = windows.CancelIoEx(h, &ov)
			_ = windows.GetOverlappedResult(h, &ov, &n, true)
			return total, net.ErrClosed
		case uint32(windows.WAIT_TIMEOUT):
			_ = windows.CancelIoEx(h, &ov)
			_ = windows.GetOverlappedResult(h, &ov, &n, true)
			return total, os.ErrDeadlineExceeded
		default:
			_ = windows.CancelIoEx(h, &ov)
			_ = windows.GetOverlappedResult(h, &ov, &n, true)
			if waitErr != nil {
				return total, waitErr
			}
			return total, net.ErrClosed
		}
	}
	return total, nil
}

func (c *winPipeConn) Close() error {
	if c.closed.Swap(true) {
		return nil
	}
	c.refMu.Lock()
	h := c.h
	ev := c.closeEvent
	c.refMu.Unlock()

	if ev != 0 && ev != windows.InvalidHandle {
		_ = windows.SetEvent(ev)
	}
	if h != 0 && h != windows.InvalidHandle {
		_ = windows.CancelIoEx(h, nil)
	}
	c.release()
	return nil
}

func (c *winPipeConn) LocalAddr() net.Addr  { return pipeAddr(c.addr) }
func (c *winPipeConn) RemoteAddr() net.Addr { return pipeAddr(c.addr) }

func (c *winPipeConn) SetDeadline(t time.Time) error {
	_ = c.SetReadDeadline(t)
	_ = c.SetWriteDeadline(t)
	return nil
}

func (c *winPipeConn) SetReadDeadline(t time.Time) error {
	if t.IsZero() {
		c.readDeadline.Store(0)
	} else {
		c.readDeadline.Store(t.UnixNano())
	}
	return nil
}

func (c *winPipeConn) SetWriteDeadline(t time.Time) error {
	if t.IsZero() {
		c.writeDeadline.Store(0)
	} else {
		c.writeDeadline.Store(t.UnixNano())
	}
	return nil
}
