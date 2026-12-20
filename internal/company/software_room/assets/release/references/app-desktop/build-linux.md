# Script Mẫu: `scripts/build_linux.ps1`

Dùng mẫu này **chỉ khi repo mục tiêu có hỗ trợ Linux** và **Owner yêu cầu** tạo mới hoặc chuẩn hóa `scripts/build_linux.ps1` (chạy trên PowerShell Core `pwsh`). Cần thay thế toàn bộ các placeholder `<...>` cho phù hợp với kiến trúc Linux (`amd64`/`arm64`), định dạng gói cài đặt (`.deb`, `.rpm`, `.AppImage`, hoặc `.tar.gz`), và lệnh test của repo.

## Bảng thông số cần tùy chỉnh theo repo

| Placeholder | Ý nghĩa |
| :--- | :--- |
| `<app_name>` | Tên ứng dụng hoặc tên sản phẩm |
| `<binary_name>` | Tên file thực thi Linux sau khi build |
| `<version_file>` | Đường dẫn tương đối tới file lưu version của repo |
| `<version_read_regex>` | Regex có named group `(?<ver>[^"]+)` để trích chuỗi version và kiểm tra biên `0..99` (ví dụ `var\s+Value\s*=\s*"(?<ver>[^"]+)"`) |
| `<linux_arch>` | Kiến trúc Linux mục tiêu (`amd64` hoặc `arm64`) |
| `<package_filename_template>` | Tên file gói cài đặt Linux (ví dụ `<app_name>-$Version-linux-amd64.tar.gz`, `.deb`, hoặc `.AppImage`) |
| `<lint_command>` | Lệnh kiểm tra tĩnh mã nguồn |
| `<build_command>` | Lệnh build binary Linux xuất ra `dist/linux/<binary_name>` |
| `<test_command>` | Lệnh chạy toàn bộ bộ test |
| `<package_command>` | Lệnh đóng gói gói cài đặt Linux xuất ra `dist/linux/<package_filename_template>` |

## Mã script mẫu (`scripts/build_linux.ps1`)

```powershell
# LƯU Ý: Đây là script mẫu, khi viết script cho repo theo yêu cầu của Owner thì cần thay đổi thông số cho phù hợp.
# scripts/build_linux.ps1
# Script mẫu build Linux, chạy test, đóng gói bộ cài cho Linux và kiểm chứng SHA-256 cho <app_name> (pwsh)

param(
    [switch]$SkipTests,
    [ValidateSet("amd64", "arm64")]
    [string]$Arch = "<linux_arch>"
)

[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$OutputEncoding = [System.Text.Encoding]::UTF8
$ErrorActionPreference = "Stop"

$repoRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot ".."))
Set-Location -LiteralPath $repoRoot

$env:GOOS = "linux"
$env:GOARCH = $Arch
$utf8NoBom = [System.Text.UTF8Encoding]::new($false)

# Cấu hình thông số riêng của repo
$AppName        = "<app_name>"
$BinaryName     = "<binary_name>"
$VersionFileRel = "<version_file>"

# Đọc và kiểm tra chặt version chuẩn tắc 0 <= X, Y, Z <= 99 (không số 0 dẫn đầu) từ file version của repo
function Get-RepoVersion {
    $versionFile = Join-Path $repoRoot $VersionFileRel
    if (-not (Test-Path -LiteralPath $versionFile)) {
        throw "Thiếu file version: $versionFile"
    }
    $content = [System.IO.File]::ReadAllText($versionFile, [System.Text.Encoding]::UTF8)
    $match = [regex]::Match($content, '<version_read_regex>') # Ví dụ: 'var\s+Value\s*=\s*"(?<ver>[^"]+)"'
    if (-not $match.Success) {
        throw "Không đọc được khai báo version từ $versionFile"
    }
    $verStr = $match.Groups["ver"].Value
    if ($verStr -notmatch '^(?<maj>0|[1-9][0-9]?)\.(?<min>0|[1-9][0-9]?)\.(?<pat>0|[1-9][0-9]?)$') {
        throw "Version '$verStr' trong $versionFile không hợp lệ: bắt buộc đúng chuẩn X.Y.Z với 0 <= X, Y, Z <= 99 và không có số 0 dẫn đầu."
    }
    return $verStr
}

# Dọn thư mục build tạm an toàn trong phạm vi repo root
function Remove-SafeBuildDirectory {
    param([string]$RelativePath)
    $target = [System.IO.Path]::GetFullPath((Join-Path $repoRoot $RelativePath))
    if (-not $target.StartsWith($repoRoot + [System.IO.Path]::DirectorySeparatorChar, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw "Đường dẫn dọn dẹp vượt khỏi thư mục gốc repo: $target"
    }
    if (Test-Path -LiteralPath $target) {
        if ((Get-Item -LiteralPath $target -Force).Attributes -band [System.IO.FileAttributes]::ReparsePoint) {
            throw "Từ chối xóa qua reparse point/symlink: $target"
        }
        Remove-Item -LiteralPath $target -Recurse -Force -WhatIf:$false
    }
}

# Tính mã băm SHA-256 của gói cài đặt Linux và ghi ra checksums.txt
function Write-ChecksumsFile {
    param(
        [string]$ArtifactPath,
        [string]$ChecksumPath
    )
    if (-not (Test-Path -LiteralPath $ArtifactPath)) {
        throw "Không thể tạo checksums.txt vì thiếu artifact: $ArtifactPath"
    }
    $hash = (Get-FileHash -LiteralPath $ArtifactPath -Algorithm SHA256).Hash.ToLowerInvariant()
    $fileName = [System.IO.Path]::GetFileName($ArtifactPath)
    $line = "$hash  $fileName`n"
    [System.IO.File]::WriteAllText($ChecksumPath, $line, $utf8NoBom)
}

$Version = Get-RepoVersion

Write-Host ">>> [1/5] Chạy kiểm tra tĩnh (<lint_command>)..." -ForegroundColor Cyan
<lint_command>
if ($LASTEXITCODE -ne 0) {
    throw "Kiểm tra tĩnh thất bại với exit code $LASTEXITCODE"
}

Write-Host ">>> [2/5] Làm sạch thư mục dist/linux..." -ForegroundColor Cyan
Remove-SafeBuildDirectory -RelativePath "dist/linux"
New-Item -ItemType Directory -Path (Join-Path $repoRoot "dist/linux") -Force | Out-Null

$binaryOut   = Join-Path $repoRoot "dist/linux/$BinaryName"
$packageOut  = Join-Path $repoRoot "dist/linux/<package_filename_template>"
$checksumOut = Join-Path $repoRoot "dist/linux/checksums.txt"

Write-Host ">>> [3/5] Build binary Linux ($Arch, v$Version)..." -ForegroundColor Cyan
<build_command>
if ($LASTEXITCODE -ne 0) {
    throw "Build Linux thất bại với exit code $LASTEXITCODE"
}

# Khi chạy trực tiếp trên máy Linux, xác minh binary trả về đúng version mới
if ($IsLinux) {
    $reportedVersion = (& $binaryOut --version).Trim()
    if ($reportedVersion -ne "$AppName $Version") {
        throw "Version binary không khớp: kỳ vọng '$AppName $Version', thực tế '$reportedVersion'"
    }
}

if (-not $SkipTests) {
    Write-Host ">>> [4/5] Chạy bộ test (<test_command>)..." -ForegroundColor Cyan
    <test_command>
    if ($LASTEXITCODE -ne 0) {
        throw "Bộ test thất bại với exit code $LASTEXITCODE"
    }
} else {
    Write-Host ">>> [4/5] Bỏ qua bộ test (-SkipTests)." -ForegroundColor Yellow
}

Write-Host ">>> [5/5] Đóng gói artifact Linux và ghi checksums.txt SHA-256..." -ForegroundColor Cyan
<package_command>
if ($LASTEXITCODE -ne 0) {
    throw "Đóng gói Linux thất bại với exit code $LASTEXITCODE"
}

Write-ChecksumsFile -ArtifactPath $packageOut -ChecksumPath $checksumOut

Write-Host ">>> BUILD LINUX HOÀN TẤT THÀNH CÔNG (v$Version)!" -ForegroundColor Green
Get-ChildItem -LiteralPath (Join-Path $repoRoot "dist/linux") | Select-Object Name, Length, LastWriteTime
```
