// Reconstructed from switchacc.exe (.text 0x140ba37c0..0x140ba3920)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package updater

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

const (
	DefaultLatestReleaseURL    = "https://api.github.com/repos/dat-hoangnguyentuandat/switchacc/releases/latest"
	DefaultMSIRegistrySubKey   = `Software\switchacc\Install`
	DefaultInitialDelay        = 5 * time.Second
	DefaultCheckInterval       = 1 * time.Hour
	DefaultMaxParentWalk       = 6
	DefaultMinMSISize          = 512
	DefaultMinArchiveSize      = 128
	DefaultAPITimeout          = 30 * time.Second
	DefaultDownloadTimeout     = 10 * time.Minute
	DefaultDownloadIdleTimeout = 45 * time.Second
	DefaultMaxRetryDelay       = 2 * time.Hour

	ChecksumsAssetName = "checksums.txt"
)

type Status string

const (
	StatusIdle             Status = "idle"
	StatusChecking         Status = "checking"
	StatusDownloading      Status = "downloading"
	StatusVerifying        Status = "verifying"
	StatusReady            Status = "ready"
	StatusApplying         Status = "applying"
	StatusUpToDate         Status = "up_to_date"
	StatusDisabledDev      Status = "disabled_dev"
	StatusDisabledPortable Status = "disabled_portable"
	StatusError            Status = "error"
)

type InstallMode string

const (
	InstallModeMSI          InstallMode = "msi"
	InstallModePortable     InstallMode = "portable"
	InstallModeMacArchive   InstallMode = "mac_archive"
	InstallModeLinuxArchive InstallMode = "linux_archive"
)

func (m InstallMode) IsAutoUpdatable() bool {
	return m == InstallModeMSI || m == InstallModeMacArchive || m == InstallModeLinuxArchive
}

func (m InstallMode) IsArchiveMode() bool {
	return m == InstallModeMacArchive || m == InstallModeLinuxArchive
}

type ArchiveStage string

const (
	ArchiveStageVerifying  ArchiveStage = "verifying"
	ArchiveStageExtracting ArchiveStage = "extracting"
	ArchiveStageStaging    ArchiveStage = "staging"
	ArchiveStageRestarting ArchiveStage = "restarting"
)

type ArchiveProgress struct {
	Stage    ArchiveStage
	Fraction float64
}

type RegistryLookupFunc func(subKey, valueName string) (string, error)

var (
	ErrInvalidSemVer        = errors.New("invalid 3-part SemVer version")
	ErrPrereleaseOrDraft    = errors.New("release is draft or prerelease")
	ErrAssetNotFound        = errors.New("required release asset not found")
	ErrChecksumMismatch     = errors.New("downloaded asset SHA-256 mismatch")
	ErrInvalidBinaryHeader  = errors.New("downloaded asset failed binary header verification")
	ErrNotReady             = errors.New("no verified update is ready to apply")
	ErrNonHTTPSURL          = errors.New("non-HTTPS download URL rejected")
	ErrInstallRootMissing   = errors.New("install root is required for update")
	ErrUnsupportedPlatform  = errors.New("operation is not supported on this platform")
	ErrManualUpdateRequired = errors.New("application install location is read-only or translocated; manual update required")
	ErrDownloadStalled      = errors.New("download stalled without progress")
)

type HTTPStatusError struct {
	URL        string
	StatusCode int
	RetryAfter time.Duration
}

func (e *HTTPStatusError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("HTTP request returned status %d", e.StatusCode)
}

type GitHubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type GitHubRelease struct {
	TagName    string        `json:"tag_name"`
	Name       string        `json:"name"`
	Draft      bool          `json:"draft"`
	Prerelease bool          `json:"prerelease"`
	HTMLURL    string        `json:"html_url"`
	Assets     []GitHubAsset `json:"assets"`
}

type SemVer struct {
	Major int
	Minor int
	Patch int
	Raw   string
}

type StagingPaths struct {
	StagingDir   string
	DownloadPath string
	StagedPath   string
	HelperPath   string
	TempLogPath  string
	AssetName    string
}

type State struct {
	Status              Status
	Mode                InstallMode
	CurrentVersion      string
	LatestVersion       string
	StagedPath          string
	InstallRoot         string
	AssetName           string
	ReleaseURL          string
	LastCheckedAt       time.Time
	LastError           string
	Ready               bool
	ConsecutiveFailures int
	NextCheckAt         time.Time
}

type Config struct {
	CurrentVersion      string
	LatestReleaseURL    string
	HTTPClient          *http.Client
	ExecutablePath      string
	LocalAppDataDir     string
	MSIRegistrySubKey   string
	RegistryLookup      RegistryLookupFunc
	InitialDelay        time.Duration
	SkipInitialDelay    bool
	CheckInterval       time.Duration
	MaxParentWalk       int
	MinMSISize          int64
	MinArchiveSize      int64
	SkipDevRepoGuard    bool
	OnStateChange       func(State)
	APITimeout          time.Duration
	DownloadTimeout     time.Duration
	DownloadIdleTimeout time.Duration
	RetryBackoffs       []time.Duration
	MaxRetryDelay       time.Duration
	DisableRetryJitter  bool
	LogDir              string
	DisableFileLog      bool
	ApplyMSI            func(ApplyMSIRequest) (string, error)
	ApplyArchive        func(ApplyArchiveRequest) (string, error)
	PrepareArchive      func(context.Context, ApplyArchiveRequest) (*PreparedArchive, error)
	CommitArchive       func(*PreparedArchive, func()) (string, error)
}

type ApplyMSIRequest struct {
	TargetVersion      string
	StagedMSIPath      string
	TempLogPath        string
	InstallRoot        string
	ParentPID          int
	MsiExecPath        string
	RelaunchExePath    string
	WaitTimeoutSeconds int
	ReleaseLock        func()
	LaunchHelper       func(string) error
}

type ApplyArchiveRequest struct {
	Mode            InstallMode
	TargetVersion   string
	StagedArchive   string
	InstallRoot     string
	ExecutablePath  string
	StagingDir      string
	RelaunchExePath string
	ReleaseLock     func()
	LaunchApp       func(InstallMode, string, string) error
	OnProgress      func(ArchiveProgress)
	writableCheck   func(string) bool
	beforeSwapNew   func(string, string) error
}

type PreparedArchive struct {
	Mode                InstallMode
	TargetVersion       string
	StagedArchive       string
	InstallRoot         string
	TargetRoot          string
	MigratingLegacyRoot bool
	TargetPreExists     bool
	SameFSStage         string
	Stamp               int64
	RelaunchExePath     string
	LaunchApp           func(InstallMode, string, string) error
	beforeSwapNew       func(string, string) error
}
