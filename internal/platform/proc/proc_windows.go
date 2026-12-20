//go:build windows

package proc

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type processTreePlatform struct {
	job       windows.Handle
	startNano int64
}

var (
	modNtdll    = windows.NewLazySystemDLL("ntdll.dll")
	modIphlpapi = windows.NewLazySystemDLL("iphlpapi.dll")
	modVersion  = windows.NewLazySystemDLL("version.dll")

	procNtQueryInformationProcess = modNtdll.NewProc("NtQueryInformationProcess")
	procGetExtendedTcpTable       = modIphlpapi.NewProc("GetExtendedTcpTable")
	procGetFileVersionInfoSizeW   = modVersion.NewProc("GetFileVersionInfoSizeW")
	procGetFileVersionInfoW       = modVersion.NewProc("GetFileVersionInfoW")
	procVerQueryValueW            = modVersion.NewProc("VerQueryValueW")
)

func configureHiddenCommandPlatform(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
}

func getProcessCommandLine(handle windows.Handle) (string, error) {
	const processCommandLineInformation = 60
	var needed uint32
	r1, _, _ := procNtQueryInformationProcess.Call(
		uintptr(handle),
		processCommandLineInformation,
		0,
		0,
		uintptr(unsafe.Pointer(&needed)),
	)
	if needed == 0 {
		if r1 != 0 {
			return "", fmt.Errorf("NtQueryInformationProcess failed: 0x%X", uint32(r1))
		}
		return "", errors.New("cannot determine command line buffer size")
	}

	buf := make([]byte, needed)
	r1, _, _ = procNtQueryInformationProcess.Call(
		uintptr(handle),
		processCommandLineInformation,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&needed)),
	)
	if r1 != 0 {
		return "", fmt.Errorf("NtQueryInformationProcess failed: 0x%X", uint32(r1))
	}

	type unicodeString struct {
		Length        uint16
		MaximumLength uint16
		_             uint32
		Buffer        *uint16
	}
	if len(buf) < int(unsafe.Sizeof(unicodeString{})) {
		return "", nil
	}
	us := (*unicodeString)(unsafe.Pointer(&buf[0]))
	if us.Buffer == nil || us.Length == 0 {
		return "", nil
	}
	u16 := unsafe.Slice(us.Buffer, us.Length/2)
	return syscall.UTF16ToString(u16), nil
}

func findProcessesPlatform(filter string) ([]ProcessInfo, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, fmt.Errorf("CreateToolhelp32Snapshot failed: %w", err)
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return nil, fmt.Errorf("Process32First failed: %w", err)
	}

	lowerFilter := strings.ToLower(filter)
	var result []ProcessInfo

	for {
		exeName := syscall.UTF16ToString(entry.ExeFile[:])
		if lowerFilter == "" || strings.Contains(strings.ToLower(exeName), lowerFilter) {
			info := ProcessInfo{
				PID:       int(entry.ProcessID),
				ParentPID: int(entry.ParentProcessID),
				ExeName:   exeName,
			}

			h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, entry.ProcessID)
			if err != nil {
				h, err = windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION, false, entry.ProcessID)
			}
			if err == nil {
				if cmdLine, err := getProcessCommandLine(h); err == nil {
					info.CommandLine = cmdLine
				}
				var pathBuf [windows.MAX_PATH * 2]uint16
				pathLen := uint32(len(pathBuf))
				if err := windows.QueryFullProcessImageName(h, 0, &pathBuf[0], &pathLen); err == nil {
					info.ExePath = syscall.UTF16ToString(pathBuf[:pathLen])
				}
				var creation, exit, kernel, user windows.Filetime
				if err := windows.GetProcessTimes(h, &creation, &exit, &kernel, &user); err == nil {
					info.StartNano = creation.Nanoseconds()
				}
				_ = windows.CloseHandle(h)
			}

			result = append(result, info)
		}

		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}

	return result, nil
}

func getProcessStampPlatform(pid int) (ProcessStamp, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return ProcessStamp{}, false
	}
	defer windows.CloseHandle(h)

	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &creation, &exit, &kernel, &user); err != nil {
		return ProcessStamp{}, false
	}
	var exitCode uint32
	if err := windows.GetExitCodeProcess(h, &exitCode); err != nil {
		return ProcessStamp{}, false
	}
	const stillActive = 259
	if exitCode != stillActive || exit.LowDateTime != 0 || exit.HighDateTime != 0 {
		return ProcessStamp{}, false
	}
	return ProcessStamp{
		PID:       pid,
		StartNano: creation.Nanoseconds(),
	}, true
}

func isAlivePlatform(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)

	var exitCode uint32
	if err := windows.GetExitCodeProcess(h, &exitCode); err != nil {
		return false
	}
	return exitCode == 259
}

func discoverLoopbackPortsPlatform(pid int) ([]int, error) {
	const (
		afInet               = 2
		tcpTableOwnerPidList = 3 // TCP_TABLE_OWNER_PID_LISTENER
		mibTcpStateListen    = 2
	)
	var size uint32
	r1, _, _ := procGetExtendedTcpTable.Call(
		0,
		uintptr(unsafe.Pointer(&size)),
		0,
		afInet,
		tcpTableOwnerPidList,
		0,
	)
	if r1 != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) && r1 != 0 {
		return nil, fmt.Errorf("GetExtendedTcpTable size query returned: %v", r1)
	}
	if size < 4 {
		return nil, fmt.Errorf("no listening ports found for PID %d", pid)
	}

	buf := make([]byte, size)
	r1, _, _ = procGetExtendedTcpTable.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
		0,
		afInet,
		tcpTableOwnerPidList,
		0,
	)
	if r1 == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
		return nil, errors.New("GetExtendedTcpTable returned buffer too small")
	}
	if r1 != 0 {
		return nil, fmt.Errorf("GetExtendedTcpTable failed: %v", r1)
	}

	numEntries := binary.LittleEndian.Uint32(buf[0:4])
	const rowSize = 24
	portSet := make(map[int]struct{})

	for i := uint32(0); i < numEntries; i++ {
		off := 4 + int(i)*rowSize
		if off+rowSize > len(buf) {
			break
		}
		state := binary.LittleEndian.Uint32(buf[off : off+4])
		rowPID := int(binary.LittleEndian.Uint32(buf[off+20 : off+24]))
		if rowPID != pid || state != mibTcpStateListen {
			continue
		}
		var ip [4]byte
		copy(ip[:], buf[off+4:off+8])
		netIP := net.IP(ip[:])
		if !netIP.IsLoopback() && !netIP.IsUnspecified() {
			continue
		}
		port := int(buf[off+8])<<8 | int(buf[off+9])
		if port > 0 {
			portSet[port] = struct{}{}
		}
	}

	if len(portSet) == 0 {
		return nil, fmt.Errorf("no listening ports found for PID %d", pid)
	}
	ports := make([]int, 0, len(portSet))
	for p := range portSet {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	return ports, nil
}

func terminatePIDPlatform(ctx context.Context, pid int) error {
	if pid <= 0 || pid == os.Getpid() {
		return nil
	}
	if !isAlivePlatform(pid) {
		return nil
	}

	cmd := exec.CommandContext(ctx, "taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	var lastErr error
	if err := cmd.Run(); err != nil {
		lastErr = err
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if h, openErr := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid)); openErr == nil {
			_ = windows.TerminateProcess(h, 1)
			_ = windows.CloseHandle(h)
		}
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !isAlivePlatform(pid) {
			return nil
		}
		if !time.Now().Before(deadline) {
			break
		}
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}

	if !isAlivePlatform(pid) {
		return nil
	}
	if lastErr != nil {
		return fmt.Errorf("failed terminating pid %d: %w", pid, lastErr)
	}
	return fmt.Errorf("failed terminating pid %d: process still alive", pid)
}

func terminatePIDWithDescendantsPlatform(ctx context.Context, pid int) error {
	if pid <= 0 || pid == os.Getpid() {
		return nil
	}
	if !isAlivePlatform(pid) {
		return nil
	}

	stamp, hasStamp := getProcessStampPlatform(pid)
	var descendants []int
	if all, err := findProcessesPlatform(""); err == nil {
		descendants = collectEligibleDescendants(pid, all, os.Getpid(), stamp.StartNano)
	}

	cmd := exec.CommandContext(ctx, "taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	var lastErr error
	if err := cmd.Run(); err != nil {
		lastErr = err
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if h, openErr := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid)); openErr == nil {
			_ = windows.TerminateProcess(h, 1)
			_ = windows.CloseHandle(h)
		}
	}

	for _, dpid := range descendants {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !isAlivePlatform(dpid) {
			continue
		}
		if h, openErr := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(dpid)); openErr == nil {
			_ = windows.TerminateProcess(h, 1)
			_ = windows.CloseHandle(h)
		} else {
			dcmd := exec.CommandContext(ctx, "taskkill", "/F", "/PID", strconv.Itoa(dpid))
			dcmd.SysProcAttr = &syscall.SysProcAttr{
				HideWindow:    true,
				CreationFlags: windows.CREATE_NO_WINDOW,
			}
			_ = dcmd.Run()
		}
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !isAlivePlatform(pid) || (hasStamp && !MatchesStamp(stamp)) {
			return nil
		}
		if !time.Now().Before(deadline) {
			break
		}
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}

	if !isAlivePlatform(pid) || (hasStamp && !MatchesStamp(stamp)) {
		return nil
	}
	if lastErr != nil {
		return fmt.Errorf("failed terminating pid %d: %w", pid, lastErr)
	}
	return fmt.Errorf("failed terminating pid %d: process still alive", pid)
}

func terminateByNamePlatform(ctx context.Context, name string) error {
	imageName := name
	if !strings.HasSuffix(strings.ToLower(imageName), ".exe") {
		imageName += ".exe"
	}

	cmd := exec.CommandContext(ctx, "taskkill", "/F", "/IM", imageName)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	_ = cmd.Run()
	if err := ctx.Err(); err != nil {
		return err
	}

	procs, err := findProcessesPlatform(strings.ToLower(imageName))
	if err != nil {
		return nil
	}
	selfPID := os.Getpid()
	for _, p := range procs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if p.PID == selfPID || !strings.EqualFold(p.ExeName, imageName) {
			continue
		}
		if isAlivePlatform(p.PID) {
			return fmt.Errorf("failed terminating process %s (pid %d still alive)", imageName, p.PID)
		}
	}
	return nil
}

func readAppVersionPlatform(appPath string) (string, error) {
	cleaned := filepath.Clean(strings.TrimSpace(appPath))
	if cleaned == "" || cleaned == "." {
		return "", errors.New("empty executable path")
	}
	if _, err := os.Stat(cleaned); err != nil {
		return "", err
	}

	pathPtr, err := windows.UTF16PtrFromString(cleaned)
	if err != nil {
		return "", err
	}
	var handle uint32
	size, _, _ := procGetFileVersionInfoSizeW.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		uintptr(unsafe.Pointer(&handle)),
	)
	if size == 0 {
		return "", errors.New("GetFileVersionInfoSizeW returned 0")
	}

	buf := make([]byte, size)
	r1, _, _ := procGetFileVersionInfoW.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		0,
		size,
		uintptr(unsafe.Pointer(&buf[0])),
	)
	if r1 == 0 {
		return "", errors.New("GetFileVersionInfoW failed")
	}

	subBlock, _ := windows.UTF16PtrFromString(`\`)
	var infoPtr uintptr
	var infoLen uint32
	r1, _, _ = procVerQueryValueW.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(subBlock)),
		uintptr(unsafe.Pointer(&infoPtr)),
		uintptr(unsafe.Pointer(&infoLen)),
	)
	if r1 == 0 || infoPtr == 0 {
		return "", errors.New("VerQueryValueW failed")
	}

	type vsFixedFileInfo struct {
		Signature        uint32
		StrucVersion     uint32
		FileVersionMS    uint32
		FileVersionLS    uint32
		ProductVersionMS uint32
		ProductVersionLS uint32
	}
	fixed := (*vsFixedFileInfo)(unsafe.Pointer(infoPtr))
	major := (fixed.FileVersionMS >> 16) & 0xffff
	minor := fixed.FileVersionMS & 0xffff
	patch := (fixed.FileVersionLS >> 16) & 0xffff
	build := fixed.FileVersionLS & 0xffff
	if build == 0 {
		return fmt.Sprintf("%d.%d.%d", major, minor, patch), nil
	}
	return fmt.Sprintf("%d.%d.%d.%d", major, minor, patch, build), nil
}

func startInProcessTreePlatform(cmd *exec.Cmd) (*ProcessTree, error) {
	var job windows.Handle
	if h, err := windows.CreateJobObject(nil, nil); err == nil {
		var limitInfo windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		limitInfo.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err := windows.SetInformationJobObject(
			h,
			windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&limitInfo)),
			uint32(unsafe.Sizeof(limitInfo)),
		); err != nil {
			_ = windows.CloseHandle(h)
		} else {
			job = h
		}
	}

	attr := &syscall.SysProcAttr{}
	if cmd.SysProcAttr != nil {
		*attr = *cmd.SysProcAttr
	}
	suspended := false
	if job != 0 && attr.CreationFlags&windows.CREATE_SUSPENDED == 0 {
		attr.CreationFlags |= windows.CREATE_SUSPENDED
		suspended = true
	}
	cmd.SysProcAttr = attr

	if err := cmd.Start(); err != nil {
		if job != 0 {
			_ = windows.CloseHandle(job)
		}
		return nil, err
	}

	pid := cmd.Process.Pid
	if job != 0 {
		if h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid)); err == nil {
			if err := windows.AssignProcessToJobObject(job, h); err != nil {
				_ = windows.CloseHandle(job)
				job = 0
			}
			_ = windows.CloseHandle(h)
		} else {
			_ = windows.CloseHandle(job)
			job = 0
		}
	}

	stamp, _ := getProcessStampPlatform(pid)

	if suspended {
		resumed, err := resumeProcessThreads(uint32(pid))
		if err != nil || resumed == 0 {
			if job != 0 {
				_ = windows.TerminateJobObject(job, 1)
				_ = windows.CloseHandle(job)
			}
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			if err != nil {
				return nil, fmt.Errorf("resume spawned process %d: %w", pid, err)
			}
			return nil, fmt.Errorf("resume spawned process %d: no threads resumed", pid)
		}
	}

	return &ProcessTree{
		pid: pid,
		platform: processTreePlatform{
			job:       job,
			startNano: stamp.StartNano,
		},
	}, nil
}

func resumeProcessThreads(pid uint32) (int, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return 0, fmt.Errorf("CreateToolhelp32Snapshot(TH32CS_SNAPTHREAD): %w", err)
	}
	defer windows.CloseHandle(snap)

	var te windows.ThreadEntry32
	te.Size = uint32(unsafe.Sizeof(te))
	if err := windows.Thread32First(snap, &te); err != nil {
		return 0, fmt.Errorf("Thread32First: %w", err)
	}

	resumed := 0
	for {
		if te.OwnerProcessID == pid {
			if h, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, te.ThreadID); err == nil {
				if _, err := windows.ResumeThread(h); err == nil {
					resumed++
				}
				_ = windows.CloseHandle(h)
			}
		}
		if err := windows.Thread32Next(snap, &te); err != nil {
			break
		}
	}
	return resumed, nil
}

func terminateProcessTreePlatform(ctx context.Context, pid int, platform processTreePlatform) error {
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
	}
	if err := ctx.Err(); err != nil {
		if platform.job != 0 {
			_ = windows.CloseHandle(platform.job)
		}
		return err
	}

	if platform.job != 0 {
		defer windows.CloseHandle(platform.job)
		_ = windows.TerminateJobObject(platform.job, 1)

		type jobObjectBasicAccountingInfo struct {
			TotalUserTime             int64
			TotalKernelTime           int64
			ThisPeriodTotalUserTime   int64
			ThisPeriodTotalKernelTime int64
			TotalPageFaultCount       uint32
			TotalProcesses            uint32
			ActiveProcesses           uint32
			TotalTerminatedProcesses  uint32
		}
		const jobObjectBasicAccountingInformation = 1

		for {
			var info jobObjectBasicAccountingInfo
			var retLen uint32
			err := windows.QueryInformationJobObject(
				platform.job,
				jobObjectBasicAccountingInformation,
				uintptr(unsafe.Pointer(&info)),
				uint32(unsafe.Sizeof(info)),
				&retLen,
			)
			if err != nil || info.ActiveProcesses == 0 {
				break
			}
			timer := time.NewTimer(25 * time.Millisecond)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				break
			}
			if ctx.Err() != nil {
				break
			}
		}
	}

	if pid > 0 && isAlivePlatform(pid) {
		_ = terminatePIDPlatform(ctx, pid)
	}
	if pid > 0 {
		terminateDescendantsBFSWindows(ctx, pid, platform.startNano)
	}
	return nil
}

func terminateDescendantsBFSWindows(ctx context.Context, rootPID int, rootStartNano int64) {
	all, err := findProcessesPlatform("")
	if err != nil || len(all) == 0 {
		return
	}
	childrenByParent := make(map[int][]ProcessInfo, len(all))
	for _, p := range all {
		if p.ParentPID > 0 {
			childrenByParent[p.ParentPID] = append(childrenByParent[p.ParentPID], p)
		}
	}

	selfPID := os.Getpid()
	visited := map[int]struct{}{rootPID: {}}
	queue := []int{rootPID}
	var targets []int

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, child := range childrenByParent[cur] {
			if _, seen := visited[child.PID]; seen {
				continue
			}
			visited[child.PID] = struct{}{}
			if child.PID <= 0 || child.PID == selfPID {
				continue
			}
			if rootStartNano > 0 && child.StartNano > 0 && child.StartNano < rootStartNano {
				continue
			}
			targets = append(targets, child.PID)
			queue = append(queue, child.PID)
		}
	}

	for i := len(targets) - 1; i >= 0; i-- {
		if ctx != nil && ctx.Err() != nil {
			return
		}
		dpid := targets[i]
		if !isAlivePlatform(dpid) {
			continue
		}
		if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(dpid)); err == nil {
			_ = windows.TerminateProcess(h, 1)
			_ = windows.CloseHandle(h)
		} else {
			_ = terminatePIDPlatform(ctx, dpid)
		}
	}
}
