package webui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"switchacc/internal/core/storage"
	"switchacc/internal/core/version"
	"switchacc/updater"
)

type UpdateStatusDTO struct {
	Status          string `json:"status"` // idle | checking | available | downloading | installing | up_to_date | error
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion,omitempty"`
	ReleaseName     string `json:"releaseName,omitempty"`
	ReleaseNotes    string `json:"releaseNotes,omitempty"`
	ReleaseURL      string `json:"releaseUrl,omitempty"`
	AssetName       string `json:"assetName,omitempty"`
	AssetURL        string `json:"assetUrl,omitempty"`
	ChecksumURL     string `json:"checksumUrl,omitempty"`
	Progress        int    `json:"progress"`
	DownloadedBytes int64  `json:"downloadedBytes"`
	TotalBytes      int64  `json:"totalBytes"`
	Error           string `json:"error,omitempty"`
	CheckedAt       int64  `json:"checkedAt,omitempty"`
}

type appUpdaterState struct {
	mu   sync.RWMutex
	dto  UpdateStatusDTO
	busy bool
}

func newAppUpdaterState() *appUpdaterState {
	return &appUpdaterState{
		dto: UpdateStatusDTO{
			Status:         "idle",
			CurrentVersion: version.Version,
		},
	}
}

func (u *appUpdaterState) snapshot() UpdateStatusDTO {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.dto
}

func (u *appUpdaterState) update(fn func(*UpdateStatusDTO)) {
	u.mu.Lock()
	fn(&u.dto)
	u.mu.Unlock()
}

type ghReleasePayload struct {
	TagName    string `json:"tag_name"`
	Name       string `json:"name"`
	Body       string `json:"body"`
	HTMLURL    string `json:"html_url"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Size               int64  `json:"size"`
	} `json:"assets"`
}

func (b *Backend) checkGitHubRelease(ctx context.Context) UpdateStatusDTO {
	b.updState.update(func(d *UpdateStatusDTO) {
		d.Status = "checking"
		d.AssetName, d.AssetURL, d.ChecksumURL = "", "", ""
		d.LatestVersion, d.ReleaseName, d.ReleaseNotes, d.ReleaseURL = "", "", "", ""
		d.CurrentVersion = version.Version
		d.Error = ""
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, updater.DefaultLatestReleaseURL, nil)
	if err != nil {
		b.updState.update(func(d *UpdateStatusDTO) {
			d.Status = "error"
			d.Error = err.Error()
			d.CheckedAt = time.Now().UnixMilli()
		})
		return b.updState.snapshot()
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "switchacc/"+version.Version)

	cli := &http.Client{Timeout: 20 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		b.updState.update(func(d *UpdateStatusDTO) {
			d.Status = "error"
			d.Error = "Không thể kết nối GitHub Releases: " + err.Error()
			d.CheckedAt = time.Now().UnixMilli()
		})
		return b.updState.snapshot()
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		b.updState.update(func(d *UpdateStatusDTO) {
			d.Status = "up_to_date"
			d.LatestVersion = version.Version
			d.CheckedAt = time.Now().UnixMilli()
		})
		return b.updState.snapshot()
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b.updState.update(func(d *UpdateStatusDTO) {
			d.Status = "error"
			d.Error = fmt.Sprintf("GitHub API trả về HTTP %d", resp.StatusCode)
			d.CheckedAt = time.Now().UnixMilli()
		})
		return b.updState.snapshot()
	}

	var rel ghReleasePayload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel); err != nil {
		b.updState.update(func(d *UpdateStatusDTO) {
			d.Status = "error"
			d.Error = "Lỗi đọc thông tin bản phát hành: " + err.Error()
			d.CheckedAt = time.Now().UnixMilli()
		})
		return b.updState.snapshot()
	}

	latestVer := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")

	var assetName, assetURL, checksumURL string
	for _, a := range rel.Assets {
		low := strings.ToLower(strings.TrimSpace(a.Name))
		if low == "checksums.txt" {
			checksumURL = a.BrowserDownloadURL
			continue
		}
		if runtime.GOOS == "windows" {
			if low == "switchacc-windows-amd64.exe" || low == "switchacc.exe" || (strings.HasPrefix(low, "switchacc") && strings.HasSuffix(low, ".exe")) {
				if assetURL == "" || strings.Contains(low, "amd64") {
					assetName = a.Name
					assetURL = a.BrowserDownloadURL
				}
			}
		}
	}

	isNewer := false
	if !rel.Draft && !rel.Prerelease {
		if newer, _, _, err := updater.IsRemoteNewer(version.Version, latestVer); err == nil {
			isNewer = newer
		}
	}

	b.updState.update(func(d *UpdateStatusDTO) {
		d.CurrentVersion = version.Version
		d.LatestVersion = latestVer
		d.ReleaseName = rel.Name
		d.ReleaseNotes = rel.Body
		d.ReleaseURL = rel.HTMLURL
		d.AssetName = assetName
		d.AssetURL = assetURL
		d.ChecksumURL = checksumURL
		d.CheckedAt = time.Now().UnixMilli()
		d.Error = ""
		if isNewer {
			d.Status = "available"
		} else {
			d.Status = "up_to_date"
		}
	})
	return b.updState.snapshot()
}

func (b *Backend) handleUpdaterStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, b.updState.snapshot())
}

func (b *Backend) handleUpdaterCheck(w http.ResponseWriter, _ *http.Request) {
	ctx, cancel := context.WithTimeout(b.ctx, 20*time.Second)
	defer cancel()
	st := b.checkGitHubRelease(ctx)
	writeJSON(w, st)
}

func (b *Backend) handleUpdaterInstall(w http.ResponseWriter, _ *http.Request) {
	st := b.updState.snapshot()
	if st.Status != "available" || strings.TrimSpace(st.AssetURL) == "" {
		http.Error(w, "Không tìm thấy gói cài đặt phù hợp trong bản phát hành mới nhất", http.StatusBadRequest)
		return
	}
	b.updState.mu.Lock()
	if b.updState.busy {
		b.updState.mu.Unlock()
		writeJSON(w, b.updState.snapshot())
		return
	}
	b.updState.busy = true
	b.updState.dto.Status = "downloading"
	b.updState.dto.Progress = 0
	b.updState.dto.DownloadedBytes = 0
	b.updState.dto.TotalBytes = 0
	b.updState.dto.Error = ""
	b.updState.mu.Unlock()

	go b.downloadAndApplySelfUpdate(st)
	writeJSON(w, map[string]any{"ok": true, "status": "downloading"})
}

func (b *Backend) downloadAndApplySelfUpdate(st UpdateStatusDTO) {
	defer func() {
		b.updState.mu.Lock()
		b.updState.busy = false
		b.updState.mu.Unlock()
	}()

	fail := func(msg string) {
		b.appendAppLog("ERROR", "Updater: "+msg)
		b.updState.update(func(d *UpdateStatusDTO) {
			d.Status = "error"
			d.Error = msg
		})
	}

	updDir := filepath.Join(storage.ResolveAppDataDir(), "updates")
	if err := os.MkdirAll(updDir, 0o755); err != nil {
		fail("Không thể tạo thư mục cập nhật: " + err.Error())
		return
	}
	stagedExe := filepath.Join(updDir, "switchacc-new.exe")
	_ = os.Remove(stagedExe)

	cli := &http.Client{Timeout: 10 * time.Minute}
	req, err := http.NewRequestWithContext(b.ctx, http.MethodGet, st.AssetURL, nil)
	if err != nil {
		fail(err.Error())
		return
	}
	req.Header.Set("User-Agent", "switchacc/"+version.Version)

	resp, err := cli.Do(req)
	if err != nil {
		fail("Tải xuống thất bại: " + err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		fail(fmt.Sprintf("Tải xuống thất bại (HTTP %d)", resp.StatusCode))
		return
	}

	f, err := os.OpenFile(stagedExe, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		fail("Không thể ghi tệp cập nhật: " + err.Error())
		return
	}
	hasher := sha256.New()
	total := resp.ContentLength
	var downloaded int64
	buf := make([]byte, 32*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				fail("Lỗi ghi tệp: " + werr.Error())
				return
			}
			_, _ = hasher.Write(buf[:n])
			downloaded += int64(n)
			pct := 0
			if total > 0 {
				pct = int((downloaded * 100) / total)
				if pct > 99 {
					pct = 99
				}
			}
			b.updState.update(func(d *UpdateStatusDTO) {
				d.DownloadedBytes = downloaded
				d.TotalBytes = total
				d.Progress = pct
			})
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = f.Close()
			fail("Kết nối tải xuống bị ngắt: " + rerr.Error())
			return
		}
	}
	_ = f.Close()

	// Verify Windows PE header ("MZ")
	if header, err := os.ReadFile(stagedExe); err != nil || len(header) < 2 || header[0] != 'M' || header[1] != 'Z' {
		fail("Tệp tải về không phải tệp thực thi Windows hợp lệ")
		return
	}

	// Verify SHA-256 against checksums.txt if published
	if strings.TrimSpace(st.ChecksumURL) != "" {
		actualHash := strings.ToLower(hex.EncodeToString(hasher.Sum(nil)))
		if cerr := verifyReleaseChecksum(b.ctx, st.ChecksumURL, st.AssetName, actualHash); cerr != nil {
			fail(cerr.Error())
			return
		}
	}

	b.updState.update(func(d *UpdateStatusDTO) {
		d.Status = "installing"
		d.Progress = 100
	})

	curExe, err := os.Executable()
	if err != nil {
		fail("Không xác định được đường dẫn switchacc.exe hiện tại")
		return
	}

	if runtime.GOOS == "windows" {
		scriptPath := filepath.Join(updDir, "apply_update.cmd")
		pid := os.Getpid()
		script := fmt.Sprintf(`@echo off
setlocal
set "PID=%d"
set "SRC=%s"
set "DST=%s"
for /L %%%%i in (1,1,40) do (
  tasklist /FI "PID eq %%PID%%" 2>nul | find "%%PID%%" >nul
  if errorlevel 1 goto replace
  timeout /t 1 /nobreak >nul
)
:replace
for /L %%%%i in (1,1,15) do (
  move /Y "%%SRC%%" "%%DST%%" >nul 2>&1
  if not errorlevel 1 goto launch
  timeout /t 1 /nobreak >nul
)
:launch
start "" "%%DST%%"
del "%%~f0" >nul 2>&1
`, pid, stagedExe, curExe)
		if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
			fail("Không tạo được script cài đặt: " + err.Error())
			return
		}
		cmd := exec.Command("cmd.exe", "/c", "start", "/min", "", "cmd.exe", "/c", scriptPath)
		if err := cmd.Start(); err != nil {
			fail("Không thể khởi chạy tiến trình cập nhật: " + err.Error())
			return
		}
		b.appendAppLog("INFO", fmt.Sprintf("Đang áp dụng cập nhật v%s -> v%s", version.Version, st.LatestVersion))
		time.Sleep(800 * time.Millisecond)
		os.Exit(0)
	}
}

func verifyReleaseChecksum(ctx context.Context, checksumURL, assetName, actualHex string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checksumURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "switchacc/"+version.Version)
	cli := &http.Client{Timeout: 15 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return fmt.Errorf("không tải được checksums.txt: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return nil
	}
	target := strings.ToLower(strings.TrimSpace(assetName))
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(strings.TrimSpace(fields[0]))
		name := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(fields[1]), "*"))
		if name == target || filepath.Base(name) == target {
			if hash != actualHex {
				return fmt.Errorf("sai mã kiểm tra SHA-256 cho %s", assetName)
			}
			return nil
		}
	}
	return nil
}
