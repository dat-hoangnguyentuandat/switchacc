# Script Mẫu: `scripts/build_windows.ps1`

Dùng mẫu này khi **Owner yêu cầu** tạo mới hoặc chuẩn hóa `scripts/build_windows.ps1` cho repository có hỗ trợ Windows. Script thực hiện kiểm tra biên version `0..99` (không số `0` dẫn đầu), đồng bộ version trong các file README/tài nguyên Win32, kiểm tra tĩnh (`vet`/lint), build binary sạch, chạy test suite, đóng gói gói cài đặt Windows theo chuẩn có tên OS (`<app_name>-<Version>-windows-<arch>.msi`) và tạo file `checksums.txt` SHA-256.

## Bảng thông số cần tùy chỉnh theo repo

| Placeholder | Ý nghĩa |
| :--- | :--- |
| `<app_name>` | Tên ứng dụng hoặc tên sản phẩm |
| `<binary_name>` | Tên file thực thi Windows sau khi biên dịch (ví dụ `app.exe`) |
| `<version_file>` | Đường dẫn tương đối tới file lưu version của repo |
| `<version_read_regex>` | Regex có named group `(?<ver>[^"]+)` để trích chuỗi version và kiểm tra biên `0..99` (ví dụ `var\s+Value\s*=\s*"(?<ver>[^"]+)"`) |
| `<marker_prefix>` | Tiền tố comment marker trong các file README |
| `<package_filename_template>` | Tên file gói cài đặt Windows đúng chuẩn có OS (ví dụ `<app_name>-$Version-windows-amd64.msi`) |
| `<lint_command>` | Lệnh kiểm tra tĩnh mã nguồn (ví dụ `go vet ./...`, `npm run lint`) |
| `<build_command>` | Lệnh build binary Windows xuất ra `dist/bin/<binary_name>` |
| `<test_command>` | Lệnh chạy toàn bộ bộ test (ví dụ `go test ./... -count=1`) |
| `<package_command>` | Lệnh đóng gói bộ cài Windows (ví dụ `wix build ...` hoặc công cụ đóng gói của repo) |

## Mã script mẫu (`scripts/build_windows.ps1`)

```powershell
# LƯU Ý: Đây là script mẫu, khi viết script cho repo theo yêu cầu của Owner thì cần thay đổi thông số cho phù hợp.
# scripts/build_windows.ps1
# Script mẫu build Windows, khóa biên 0..99, đồng bộ tài nguyên/README, chạy test, đóng gói bộ cài <app_name>-<Version>-windows-<arch>.msi và kiểm chứng SHA-256 cho <app_name>

param(
    [switch]$SyncOnly,
    [switch]$SkipTests
)

[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$OutputEncoding = [System.Text.Encoding]::UTF8
$ErrorActionPreference = "Stop"

$repoRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot ".."))
Set-Location -LiteralPath $repoRoot

$env:GOOS = "windows"
$env:GOARCH = "amd64"
$utf8NoBom = New-Object System.Text.UTF8Encoding($false)

# Cấu hình thông số riêng của repo
$AppName        = "<app_name>"
$BinaryName     = "<binary_name>"
$VersionFileRel = "<version_file>"
$MarkerPrefix   = "<marker_prefix>"
$ReadmeFiles    = @("README.md", "README_EN.md", "README_VN.md")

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

# Đồng bộ chuỗi version vào README.md, README_EN.md, README_VN.md và file tài nguyên Win32 (nếu có)
function Sync-VersionTargets {
    param([string]$Version)

    $versionPattern     = "<!-- ${MarkerPrefix}:version:start -->.*?<!-- ${MarkerPrefix}:version:end -->"
    $pkgPattern         = "<!-- ${MarkerPrefix}:package:start -->.*?<!-- ${MarkerPrefix}:package:end -->"
    $packageName        = "<package_filename_template>" # Ví dụ: "$AppName-$Version-windows-amd64.msi"
    $versionReplacement = "<!-- ${MarkerPrefix}:version:start -->``$Version``<!-- ${MarkerPrefix}:version:end -->"
    $pkgReplacement     = "<!-- ${MarkerPrefix}:package:start -->``$packageName``<!-- ${MarkerPrefix}:package:end -->"

    foreach ($relPath in $ReadmeFiles) {
        $fullPath = Join-Path $repoRoot $relPath
        if (-not (Test-Path -LiteralPath $fullPath)) {
            throw "Thiếu file README để đồng bộ version: $relPath"
        }
        $raw = [System.IO.File]::ReadAllText($fullPath, [System.Text.Encoding]::UTF8)
        $eol = if ($raw.Contains("`r`n")) { "`r`n" } else { "`n" }
        $updated = [regex]::Replace($raw, $versionPattern, $versionReplacement, [System.Text.RegularExpressions.RegexOptions]::Singleline)
        $updated = [regex]::Replace($updated, $pkgPattern, $pkgReplacement, [System.Text.RegularExpressions.RegexOptions]::Singleline)
        $updated = $updated -replace "\r?\n", $eol
        if ($updated -cne $raw) {
            [System.IO.File]::WriteAllText($fullPath, $updated, $utf8NoBom)
        }
    }

    # Tùy chọn: nếu repo có file Win32 resource (ví dụ app.rc), đồng bộ FILEVERSION / PRODUCTVERSION tại đây
    $rcPath = Join-Path $repoRoot "app.rc"
    if (Test-Path -LiteralPath $rcPath) {
        $commaVer = ($Version -replace '\.', ',') + ",0"
        $rcRaw = [System.IO.File]::ReadAllText($rcPath, [System.Text.Encoding]::UTF8)
        $rcEol = if ($rcRaw.Contains("`r`n")) { "`r`n" } else { "`n" }
        $rcUpdated = $rcRaw
        $rcUpdated = [regex]::Replace($rcUpdated, '(?m)^(\s*FILEVERSION\s+)\d+,\d+,\d+,\d+([^\S\r\n]*\r?)$', "`${1}$commaVer`${2}")
        $rcUpdated = [regex]::Replace($rcUpdated, '(?m)^(\s*PRODUCTVERSION\s+)\d+,\d+,\d+,\d+([^\S\r\n]*\r?)$', "`${1}$commaVer`${2}")
        $rcUpdated = [regex]::Replace($rcUpdated, '(?m)^(\s*VALUE\s+"FileVersion",\s*")[0-9.]+("[^\S\r\n]*\r?)$', "`${1}$Version`${2}")
        $rcUpdated = [regex]::Replace($rcUpdated, '(?m)^(\s*VALUE\s+"ProductVersion",\s*")[0-9.]+("[^\S\r\n]*\r?)$', "`${1}$Version`${2}")
        $rcUpdated = $rcUpdated -replace "\r?\n", $rcEol
        if ($rcUpdated -cne $rcRaw) {
            [System.IO.File]::WriteAllText($rcPath, $rcUpdated, $utf8NoBom)
        }
    }
}

# Dọn thư mục build tạm an toàn trong phạm vi repo root (chặn path traversal / symlink)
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

# Tính mã băm SHA-256 của gói cài đặt và ghi ra file checksums.txt chuẩn Unix format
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
Write-Host ">>> [1/6] Đồng bộ version $Version cho README và tài nguyên..." -ForegroundColor Cyan
Sync-VersionTargets -Version $Version

if ($SyncOnly) {
    Write-Host ">>> [SyncOnly] Đã đồng bộ version $Version thành công." -ForegroundColor Green
    exit 0
}

Write-Host ">>> [2/6] Chạy kiểm tra tĩnh (<lint_command>)..." -ForegroundColor Cyan
<lint_command>
if ($LASTEXITCODE -ne 0) {
    throw "Kiểm tra tĩnh thất bại với exit code $LASTEXITCODE"
}

Write-Host ">>> [3/6] Làm sạch thư mục dist/bin..." -ForegroundColor Cyan
Remove-SafeBuildDirectory -RelativePath "dist"
New-Item -ItemType Directory -Path (Join-Path $repoRoot "dist/bin") -Force | Out-Null

$binaryOut   = Join-Path $repoRoot "dist/bin/$BinaryName"
$packageOut  = Join-Path $repoRoot "dist/bin/<package_filename_template>"
$checksumOut = Join-Path $repoRoot "dist/bin/checksums.txt"

Write-Host ">>> [4/6] Build binary Windows (v$Version)..." -ForegroundColor Cyan
<build_command>
if ($LASTEXITCODE -ne 0) {
    throw "Build Windows thất bại với exit code $LASTEXITCODE"
}

# Kiểm tra binary vừa build trả về đúng chuỗi version mới
$reportedVersion = (& $binaryOut --version).Trim()
if ($reportedVersion -ne "$AppName $Version") {
    throw "Version binary không khớp: kỳ vọng '$AppName $Version', thực tế '$reportedVersion'"
}

if (-not $SkipTests) {
    Write-Host ">>> [5/6] Chạy toàn bộ bộ test (<test_command>)..." -ForegroundColor Cyan
    <test_command>
    if ($LASTEXITCODE -ne 0) {
        throw "Bộ test thất bại với exit code $LASTEXITCODE"
    }
} else {
    Write-Host ">>> [5/6] Bỏ qua bộ test (-SkipTests)." -ForegroundColor Yellow
}

Write-Host ">>> [6/6] Đóng gói bộ cài Windows và tạo checksums.txt SHA-256..." -ForegroundColor Cyan
<package_command>
if ($LASTEXITCODE -ne 0) {
    throw "Đóng gói Windows thất bại với exit code $LASTEXITCODE"
}

Write-ChecksumsFile -ArtifactPath $packageOut -ChecksumPath $checksumOut

Write-Host ">>> BUILD WINDOWS HOÀN TẤT THÀNH CÔNG (v$Version)!" -ForegroundColor Green
Get-ChildItem -LiteralPath (Join-Path $repoRoot "dist/bin") | Select-Object Name, Length, LastWriteTime
```
