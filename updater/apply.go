// Reconstructed from switchacc.exe (.text 0x140b84660..0x140b852e0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package updater

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const msiHelperScriptTemplate = `param()
$ErrorActionPreference = 'Continue'
$ParentPid = %d
$StagedMsi = '%s'
$TempLog = '%s'
$InstallRoot = '%s'
$ExePath = '%s'
$MsiExecExe = '%s'
$WaitTimeoutSec = %d

$deadline = [DateTime]::UtcNow.AddSeconds($WaitTimeoutSec)
while ([DateTime]::UtcNow -lt $deadline) {
    $proc = Get-Process -Id $ParentPid -ErrorAction SilentlyContinue
    if ($null -eq $proc) {
        break
    }
    Start-Sleep -Milliseconds 150
}

$tempLogDir = Split-Path -Parent $TempLog
if ($tempLogDir -and -not (Test-Path -LiteralPath $tempLogDir)) {
    New-Item -ItemType Directory -Path $tempLogDir -Force | Out-Null
}

$msiArgs = @('/i', ('"' + $StagedMsi + '"'), '/qb!', '/norestart', 'TCS_AUTO_UPDATE=1', '/l*v', ('"' + $TempLog + '"'))
$msiProc = Start-Process -FilePath $MsiExecExe -ArgumentList $msiArgs -Wait -PassThru -WindowStyle Normal
$exitCode = if ($null -ne $msiProc) { [int]$msiProc.ExitCode } else { -1 }

try {
    $logsDir = Join-Path $InstallRoot 'logs'
    if (-not (Test-Path -LiteralPath $logsDir)) {
        New-Item -ItemType Directory -Path $logsDir -Force | Out-Null
    }
    $destLog = Join-Path $logsDir (Split-Path -Leaf $TempLog)
    if (Test-Path -LiteralPath $TempLog) {
        Copy-Item -LiteralPath $TempLog -Destination $destLog -Force -ErrorAction SilentlyContinue
    }
    $summaryPath = Join-Path $logsDir 'msi_update_summary.log'
    $stamp = [DateTime]::UtcNow.ToString('o')
    $summaryLine = "$stamp | msiexec_exit=$exitCode | package=$StagedMsi" + [Environment]::NewLine
    [System.IO.File]::AppendAllText($summaryPath, $summaryLine, [System.Text.UTF8Encoding]::new($false))
} catch {
}

if ($exitCode -eq 0) {
    if (Test-Path -LiteralPath $StagedMsi) {
        Remove-Item -LiteralPath $StagedMsi -Force -ErrorAction SilentlyContinue
    }
}

if (Test-Path -LiteralPath $ExePath) {
    Start-Process -FilePath $ExePath -WorkingDirectory $InstallRoot
}
`

func escapePSQuote(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

func BuildMSIHelperScript(req ApplyMSIRequest) (string, error) {
	stagedMSI := cleanAbsPath(req.StagedMSIPath)
	if stagedMSI == "" {
		return "", fmt.Errorf("%w: staged MSI path is empty", ErrNotReady)
	}
	installRoot := cleanAbsPath(req.InstallRoot)
	if installRoot == "" {
		return "", ErrInstallRootMissing
	}
	tempLog := cleanAbsPath(req.TempLogPath)
	if tempLog == "" {
		ver := strings.TrimSpace(req.TargetVersion)
		if ver == "" {
			ver = "latest"
		}
		tempLog = filepath.Join(filepath.Dir(stagedMSI), fmt.Sprintf("msi_update_%s.log", ver))
	}
	relaunchExe := cleanAbsPath(req.RelaunchExePath)
	if relaunchExe == "" {
		relaunchExe = filepath.Join(installRoot, "bin", "switchacc.exe")
	}
	msiExec := strings.TrimSpace(req.MsiExecPath)
	if msiExec == "" {
		msiExec = "msiexec.exe"
	}
	parentPID := req.ParentPID
	if parentPID <= 0 {
		parentPID = os.Getpid()
	}
	waitTimeout := req.WaitTimeoutSeconds
	if waitTimeout <= 0 {
		waitTimeout = 30
	}

	return fmt.Sprintf(
		msiHelperScriptTemplate,
		parentPID,
		escapePSQuote(stagedMSI),
		escapePSQuote(tempLog),
		escapePSQuote(installRoot),
		escapePSQuote(relaunchExe),
		escapePSQuote(msiExec),
		waitTimeout,
	), nil
}

func WriteMSIHelperScript(req ApplyMSIRequest) (string, error) {
	script, err := BuildMSIHelperScript(req)
	if err != nil {
		return "", err
	}
	stagingDir := filepath.Dir(cleanAbsPath(req.StagedMSIPath))
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		return "", err
	}
	ver := strings.TrimSpace(req.TargetVersion)
	if ver == "" {
		ver = "latest"
	}
	scriptPath := filepath.Join(stagingDir, fmt.Sprintf("msi_update_helper_%s.ps1", ver))
	payload := append([]byte{0xEF, 0xBB, 0xBF}, []byte(script)...)
	if err := os.WriteFile(scriptPath, payload, 0o600); err != nil {
		return "", err
	}
	return scriptPath, nil
}

func ApplyMSIUpdate(req ApplyMSIRequest) (string, error) {
	stagedMSI := cleanAbsPath(req.StagedMSIPath)
	info, err := os.Stat(stagedMSI)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return "", fmt.Errorf("%w: staged MSI unavailable at %s", ErrNotReady, stagedMSI)
	}
	scriptPath, err := WriteMSIHelperScript(req)
	if err != nil {
		return "", err
	}
	if req.ReleaseLock != nil {
		req.ReleaseLock()
	}
	launch := req.LaunchHelper
	if launch == nil {
		launch = startDetachedPowerShellFile
	}
	if err := launch(scriptPath); err != nil {
		return "", fmt.Errorf("launch MSI update helper %s: %w", scriptPath, err)
	}
	return scriptPath, nil
}
