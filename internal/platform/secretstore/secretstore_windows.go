//go:build windows

package secretstore

import (
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	credTypeGeneric           = 1
	credPersistLocalMachine   = 2
	maxWindowsCredentialBytes = 2560
)

var (
	modadvapi32     = windows.NewLazySystemDLL("advapi32.dll")
	procCredReadW   = modadvapi32.NewProc("CredReadW")
	procCredWriteW  = modadvapi32.NewProc("CredWriteW")
	procCredDeleteW = modadvapi32.NewProc("CredDeleteW")
	procCredFree    = modadvapi32.NewProc("CredFree")
)

type winCredential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        windows.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

func alternateWindowsTarget(target string) string {
	trimmed := strings.TrimSpace(target)
	if IsDefaultAntigravityUnifiedTarget(trimmed) {
		if strings.EqualFold(trimmed, DefaultAntigravityUnifiedTarget) {
			return DefaultAntigravityUnifiedTargetAlias
		}
		return DefaultAntigravityUnifiedTarget
	}
	if IsDefaultAntigravityTarget(trimmed) {
		if strings.EqualFold(trimmed, DefaultAntigravityTarget) {
			return DefaultAntigravityTargetAlias
		}
		return DefaultAntigravityTarget
	}
	return ""
}

func readRawSingle(target string) ([]byte, error) {
	targetPtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return nil, err
	}

	var cred *winCredential
	r1, _, callErr := procCredReadW.Call(
		uintptr(unsafe.Pointer(targetPtr)),
		uintptr(credTypeGeneric),
		0,
		uintptr(unsafe.Pointer(&cred)),
	)
	if r1 == 0 {
		if errors.Is(callErr, windows.ERROR_NOT_FOUND) {
			return nil, ErrNotFound
		}
		return nil, callErr
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(cred)))

	if cred == nil || cred.CredentialBlobSize == 0 || cred.CredentialBlob == nil {
		return []byte{}, nil
	}

	out := make([]byte, cred.CredentialBlobSize)
	src := unsafe.Slice(cred.CredentialBlob, cred.CredentialBlobSize)
	copy(out, src)
	return out, nil
}

func readRawPlatform(target string) ([]byte, error) {
	data, err := readRawSingle(target)
	if errors.Is(err, ErrNotFound) {
		if alt := alternateWindowsTarget(target); alt != "" {
			return readRawSingle(alt)
		}
	}
	return data, err
}

func writeRawPlatform(target, userName string, payload []byte) error {
	if len(payload) > maxWindowsCredentialBytes {
		return fmt.Errorf("%w: %d bytes > %d", ErrPayloadTooLarge, len(payload), maxWindowsCredentialBytes)
	}

	targetPtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	userPtr, err := windows.UTF16PtrFromString(userName)
	if err != nil {
		return err
	}

	cred := &winCredential{
		Type:               credTypeGeneric,
		TargetName:         targetPtr,
		CredentialBlobSize: uint32(len(payload)),
		CredentialBlob:     &payload[0],
		Persist:            credPersistLocalMachine,
		UserName:           userPtr,
	}

	r1, _, callErr := procCredWriteW.Call(
		uintptr(unsafe.Pointer(cred)),
		0,
	)
	if r1 == 0 {
		if errors.Is(callErr, windows.ERROR_INVALID_PARAMETER) {
			return callErr
		}
		return callErr
	}
	return nil
}

func deleteRawSingle(target string) error {
	targetPtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}

	r1, _, callErr := procCredDeleteW.Call(
		uintptr(unsafe.Pointer(targetPtr)),
		uintptr(credTypeGeneric),
		0,
	)
	if r1 == 0 {
		if errors.Is(callErr, windows.ERROR_NOT_FOUND) {
			return nil
		}
		return callErr
	}
	return nil
}

func deleteRawPlatform(target string) error {
	firstErr := deleteRawSingle(target)
	alt := alternateWindowsTarget(target)
	if alt == "" {
		return firstErr
	}
	altErr := deleteRawSingle(alt)
	if firstErr != nil {
		return firstErr
	}
	if altErr != nil {
		return altErr
	}
	return nil
}
