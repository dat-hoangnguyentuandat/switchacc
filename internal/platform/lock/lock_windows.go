//go:build windows

package lock

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	mutexModifyState = 0x00000001
	mutexSynchronize = 0x00100000
)

var (
	modkernel32    = windows.NewLazySystemDLL("kernel32.dll")
	procOpenMutexW = modkernel32.NewProc("OpenMutexW")
)

type acquireResult struct {
	guard     *Guard
	abandoned bool
	err       error
}

func createOrOpenMutex(name string) (windows.Handle, error) {
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, fmt.Errorf("invalid mutex name %q: %w", name, err)
	}

	handle, err := windows.CreateMutex(nil, false, namePtr)
	if err == nil || errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return handle, nil
	}

	if errors.Is(err, windows.ERROR_ACCESS_DENIED) && strings.HasPrefix(name, `Global\`) {
		fallbackName := `Local\` + strings.TrimPrefix(name, `Global\`)
		fallbackPtr, fbErr := windows.UTF16PtrFromString(fallbackName)
		if fbErr != nil {
			return 0, fbErr
		}
		fbHandle, fbCreateErr := windows.CreateMutex(nil, false, fallbackPtr)
		if fbCreateErr == nil || errors.Is(fbCreateErr, windows.ERROR_ALREADY_EXISTS) {
			return fbHandle, nil
		}
		return 0, fmt.Errorf("failed creating named mutex %q and fallback %q: %w", name, fallbackName, fbCreateErr)
	}

	return 0, fmt.Errorf("failed creating named mutex %q: %w", name, err)
}

func tryAcquirePlatform(name string) (*Guard, bool, error) {
	return acquireWithOptionalWait(context.Background(), name, 0, false)
}

func acquireWithOptionalWait(ctx context.Context, name string, pollInterval time.Duration, wait bool) (*Guard, bool, error) {
	ch := make(chan acquireResult, 1)

	go func() {
		runtime.LockOSThread()
		keepLocked := false
		defer func() {
			if !keepLocked {
				runtime.UnlockOSThread()
			}
		}()

		handle, err := createOrOpenMutex(name)
		if err != nil {
			ch <- acquireResult{err: err}
			return
		}

		waitMs := uint32(0)
		if wait {
			ms := pollInterval.Milliseconds()
			if ms <= 0 {
				ms = 50
			}
			waitMs = uint32(ms)
		}

		for {
			if wait {
				select {
				case <-ctx.Done():
					_ = windows.CloseHandle(handle)
					ch <- acquireResult{err: ctx.Err()}
					return
				default:
				}
			}

			event, waitErr := windows.WaitForSingleObject(handle, waitMs)
			if waitErr != nil {
				_ = windows.CloseHandle(handle)
				ch <- acquireResult{err: fmt.Errorf("WaitForSingleObject failed on mutex %q: %w", name, waitErr)}
				return
			}

			switch event {
			case windows.WAIT_OBJECT_0, windows.WAIT_ABANDONED:
				releaseReq := make(chan struct{})
				releaseDone := make(chan error, 1)
				keepLocked = true
				abandoned := event != windows.WAIT_OBJECT_0

				guard := &Guard{
					Name:      name,
					Abandoned: abandoned,
					releaseFn: func() error {
						close(releaseReq)
						return <-releaseDone
					},
				}

				ch <- acquireResult{guard: guard, abandoned: abandoned}

				<-releaseReq
				relErr := windows.ReleaseMutex(handle)
				closeErr := windows.CloseHandle(handle)
				runtime.UnlockOSThread()
				if relErr != nil {
					releaseDone <- relErr
				} else {
					releaseDone <- closeErr
				}
				return

			case uint32(windows.WAIT_TIMEOUT):
				if wait {
					continue
				}
				_ = windows.CloseHandle(handle)
				ch <- acquireResult{err: ErrAlreadyLocked}
				return

			default:
				_ = windows.CloseHandle(handle)
				ch <- acquireResult{err: fmt.Errorf("unexpected wait event %d on mutex %q", event, name)}
				return
			}
		}
	}()

	res := <-ch
	return res.guard, res.abandoned, res.err
}

func isLockedPlatform(name string) bool {
	if err := procOpenMutexW.Find(); err != nil {
		return true
	}
	ch := make(chan bool, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		ch <- probeSingleMutexOnLockedThread(name)
	}()
	return <-ch
}

func probeSingleMutexOnLockedThread(name string) bool {
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return true
	}

	r1, _, callErr := procOpenMutexW.Call(
		uintptr(mutexSynchronize|mutexModifyState),
		0,
		uintptr(unsafe.Pointer(namePtr)),
	)
	if r1 == 0 {
		if errors.Is(callErr, windows.ERROR_FILE_NOT_FOUND) {
			if strings.HasPrefix(name, `Global\`) {
				return probeSingleMutexOnLockedThread(`Local\` + strings.TrimPrefix(name, `Global\`))
			}
			return false
		}
		return true
	}

	handle := windows.Handle(r1)
	defer func() {
		_ = windows.CloseHandle(handle)
	}()

	event, waitErr := windows.WaitForSingleObject(handle, 0)
	if waitErr != nil {
		return true
	}
	if event == windows.WAIT_OBJECT_0 || event == windows.WAIT_ABANDONED {
		_ = windows.ReleaseMutex(handle)
		return false
	}
	return true
}
