# Script Mẫu: `scripts/bump_version.ps1`

Dùng mẫu này khi **Owner yêu cầu** tạo mới hoặc chuẩn hóa `scripts/bump_version.ps1` cho một repository. Cần thay thế toàn bộ các placeholder `<...>` cho phù hợp với file quản lý version, lệnh sync, lệnh test và danh sách file cần commit của repo đó, đồng thời **bắt buộc bảo toàn nguyên vẹn** quy tắc biên `0..99` (không số `0` dẫn đầu), tự cuốn Base-100 tại `.99`, và cổng khóa nhảy version `-AllowVersionJump`.

## Bảng thông số cần tùy chỉnh theo repo

| Placeholder | Ý nghĩa |
| :--- | :--- |
| `<app_name>` | Tên ứng dụng hoặc tên sản phẩm |
| `<version_file>` | Đường dẫn tương đối tới file lưu version của repo (ví dụ `internal/version/version.go`, `package.json`, `Cargo.toml`) |
| `<version_read_regex>` | Regex có named group `(?<ver>[^"]+)` để đọc nguyên chuỗi version hiện tại từ `<version_file>` và chuyển qua `Parse-StrictSemVer` (ví dụ `var\s+Value\s*=\s*"(?<ver>[^"]+)"`) |
| `<version_replace_pattern>` | Regex có capture group bao quanh chuỗi version để thay version mới trong `<version_file>` (ví dụ `(var\s+Value\s*=\s*")[^"]+(")`) |
| `<changelog_file>` | Đường dẫn file changelog (ví dụ `change.md` hoặc `CHANGELOG.md`) |
| `<marker_prefix>` | Tiền tố comment marker trong các file README (ví dụ `<app_name>`) |
| `<sync_command>` | Lệnh hoặc script đồng bộ version marker / tài nguyên (ví dụ `.\scripts\build_windows.ps1 -SyncOnly`) |
| `<test_command>` | Lệnh chạy toàn bộ bộ test của repo (ví dụ `go test ./... -count=1`, `npm test`, `cargo test`) |

## Mã script mẫu (`scripts/bump_version.ps1`)

```powershell
# LƯU Ý: Đây là script mẫu, khi viết script cho repo theo yêu cầu của Owner thì cần thay đổi thông số cho phù hợp.
# scripts/bump_version.ps1
# Script mẫu để bump version theo khóa 0..99 + tự cuốn Base-100 + cổng -AllowVersionJump,
# kiểm tra changelog, đồng bộ README.md / README_EN.md / README_VN.md, chạy test và tạo commit bump version cho <app_name>

param(
    [Parameter(Mandatory = $false)]
    [string]$Version,

    [Parameter(Mandatory = $false)]
    [ValidateSet("major", "minor", "patch")]
    [string]$Part,

    [switch]$AllowVersionJump,
    [switch]$NoCommit,
    [switch]$SkipTests
)

[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$OutputEncoding = [System.Text.Encoding]::UTF8
$ErrorActionPreference = "Stop"

$repoRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot ".."))
Set-Location -LiteralPath $repoRoot

$utf8NoBom = New-Object System.Text.UTF8Encoding($false)

# Cấu hình thông số riêng của repo (chỉnh lại khi áp dụng cho repo thực tế)
$VersionFileRel = "<version_file>"
$ChangelogRel   = "<changelog_file>"
$ReadmeFiles    = @("README.md", "README_EN.md", "README_VN.md")
$MarkerPrefix   = "<marker_prefix>"
$FilesToStage   = @(
    $VersionFileRel,
    $ChangelogRel,
    "README.md",
    "README_EN.md",
    "README_VN.md"
    # Bổ sung thêm các file khác bị đồng bộ version nếu có (ví dụ: "app.rc", "package-lock.json")
)

# Quy chuẩn bất biến 0 <= Major, Minor, Patch <= 99 (đúng 3 nhóm số nguyên, không số 0 dẫn đầu)
$StrictVersion99Pattern = '^(?<maj>0|[1-9][0-9]?)\.(?<min>0|[1-9][0-9]?)\.(?<pat>0|[1-9][0-9]?)$'

function Parse-StrictSemVer {
    param([string]$Raw)
    if ([string]::IsNullOrWhiteSpace($Raw)) {
        throw "Version không hợp lệ (rỗng): bắt buộc đúng chuẩn X.Y.Z với 0 <= X, Y, Z <= 99 và không có số 0 dẫn đầu."
    }
    $m = [regex]::Match($Raw, $StrictVersion99Pattern)
    if (-not $m.Success) {
        throw "Version '$Raw' không hợp lệ: bắt buộc đúng chuẩn X.Y.Z với 0 <= X, Y, Z <= 99, không có số 0 dẫn đầu, không tiền tố 'v' hay hậu tố."
    }
    $maj = [int]$m.Groups["maj"].Value
    $min = [int]$m.Groups["min"].Value
    $pat = [int]$m.Groups["pat"].Value
    return [PSCustomObject]@{
        Major  = $maj
        Minor  = $min
        Patch  = $pat
        String = "$maj.$min.$pat"
    }
}

function Compare-StrictSemVer {
    param(
        [PSCustomObject]$A,
        [PSCustomObject]$B
    )
    if ($A.Major -ne $B.Major) { return [System.Math]::Sign($A.Major - $B.Major) }
    if ($A.Minor -ne $B.Minor) { return [System.Math]::Sign($A.Minor - $B.Minor) }
    if ($A.Patch -ne $B.Patch) { return [System.Math]::Sign($A.Patch - $B.Patch) }
    return 0
}

# Bước tuần tự mặc định (tự cuốn Base-100 tại .99, chặn cứng tại 99.99.99)
function Get-NextSequentialVersion {
    param([PSCustomObject]$CurrentSV)
    $maj = $CurrentSV.Major
    $min = $CurrentSV.Minor
    $pat = $CurrentSV.Patch

    if ($pat -lt 99) {
        $pat++
    } elseif ($min -lt 99) {
        $min++
        $pat = 0
    } elseif ($maj -lt 99) {
        $maj++
        $min = 0
        $pat = 0
    } else {
        throw "Version hiện tại đã chạm trần tối đa 99.99.99; không thể tăng thêm phiên bản nào nữa."
    }
    return Parse-StrictSemVer -Raw "$maj.$min.$pat"
}

function Get-TargetSemVer {
    param(
        [PSCustomObject]$CurrentSV,
        [string]$RequestedVersion,
        [string]$RequestedPart
    )
    if (-not [string]::IsNullOrWhiteSpace($RequestedPart)) {
        switch ($RequestedPart) {
            "patch" { return Get-NextSequentialVersion -CurrentSV $CurrentSV }
            "minor" {
                if ($CurrentSV.Minor -ge 99) {
                    throw "Không thể tăng -Part minor từ '$($CurrentSV.String)': thành phần Minor đã chạm trần 99."
                }
                return Parse-StrictSemVer -Raw "$($CurrentSV.Major).$($CurrentSV.Minor + 1).0"
            }
            "major" {
                if ($CurrentSV.Major -ge 99) {
                    throw "Không thể tăng -Part major từ '$($CurrentSV.String)': thành phần Major đã chạm trần 99."
                }
                return Parse-StrictSemVer -Raw "$($CurrentSV.Major + 1).0.0"
            }
            default { throw "Không hỗ trợ loại bump: $RequestedPart" }
        }
    }
    return Parse-StrictSemVer -Raw ($RequestedVersion.Trim())
}

# Kiểm tra file changelog đã có mục ## [Version X.Y.Z] và có nội dung hay chưa
function Assert-ChangelogEntry {
    param([string]$NewVersion)
    $changePath = Join-Path $repoRoot $ChangelogRel
    if (-not (Test-Path -LiteralPath $changePath)) {
        throw "Thiếu file $ChangelogRel ở thư mục gốc repo."
    }
    $lines = [System.IO.File]::ReadAllLines($changePath, [System.Text.Encoding]::UTF8)
    $escaped = [regex]::Escape($NewVersion)
    $headerRegex = "^## \[Version $escaped\](?:\s*-\s*.*)?$"

    $inSection = $false
    $bodyLines = New-Object System.Collections.Generic.List[string]
    foreach ($line in $lines) {
        if (-not $inSection) {
            if ($line -match $headerRegex) { $inSection = $true }
        } else {
            if ($line -match '^## \[Version ') { break }
            $bodyLines.Add($line)
        }
    }

    if (-not $inSection) {
        throw "$ChangelogRel thiếu tiêu đề '## [Version $NewVersion]'. Phải cập nhật release notes vào $ChangelogRel trước khi bump."
    }

    $body = ($bodyLines.ToArray() -join "`n").Trim()
    $body = [regex]::Replace($body, '(?m)(?:\r?\n)*^---\s*$', '').Trim()
    if ([string]::IsNullOrWhiteSpace($body)) {
        throw "Mục '## [Version $NewVersion]' trong $ChangelogRel đang rỗng. Phải ghi rõ nội dung thay đổi trước khi bump."
    }
}

# Kiểm tra các marker đồng bộ version và gói cài đặt trong README.md, README_EN.md, README_VN.md
function Assert-ReadmeMarkers {
    $versionPattern = "<!-- ${MarkerPrefix}:version:start -->.*?<!-- ${MarkerPrefix}:version:end -->"
    $pkgPattern     = "<!-- ${MarkerPrefix}:package:start -->.*?<!-- ${MarkerPrefix}:package:end -->"

    foreach ($relPath in $ReadmeFiles) {
        $fullPath = Join-Path $repoRoot $relPath
        if (-not (Test-Path -LiteralPath $fullPath)) {
            throw "Thiếu file README bắt buộc: $relPath"
        }
        $raw = [System.IO.File]::ReadAllText($fullPath, [System.Text.Encoding]::UTF8)
        $verCount = [regex]::Matches($raw, $versionPattern, [System.Text.RegularExpressions.RegexOptions]::Singleline).Count
        $pkgCount = [regex]::Matches($raw, $pkgPattern, [System.Text.RegularExpressions.RegexOptions]::Singleline).Count
        if ($verCount -ne 1 -or $pkgCount -ne 1) {
            throw "$relPath phải có đúng 1 version marker và 1 package marker (hiện tìm thấy version=$verCount, package=$pkgCount)."
        }
    }
}

# Cập nhật chuỗi version mới vào file version gốc của repo
function Update-VersionFile {
    param([string]$NewVersion)
    $versionFile = Join-Path $repoRoot $VersionFileRel
    $raw = [System.IO.File]::ReadAllText($versionFile, [System.Text.Encoding]::UTF8)
    $eol = if ($raw.Contains("`r`n")) { "`r`n" } else { "`n" }
    $pattern = '<version_replace_pattern>' # Ví dụ: '(var\s+Value\s*=\s*")[^"]+(")'
    if (-not [regex]::IsMatch($raw, $pattern)) {
        throw "$VersionFileRel không khớp mẫu khai báo version."
    }
    $updated = [regex]::Replace($raw, $pattern, "`${1}$NewVersion`${2}")
    $updated = $updated -replace "\r?\n", $eol
    [System.IO.File]::WriteAllText($versionFile, $updated, $utf8NoBom)
}

# 1. Xác thực tham số đầu vào loại trừ lẫn nhau (-Version hoặc -Part)
$hasVersion = -not [string]::IsNullOrWhiteSpace($Version)
$hasPart = -not [string]::IsNullOrWhiteSpace($Part)
if ($hasVersion -eq $hasPart) {
    throw "Chỉ truyền đúng một trong hai tham số: -Version <X.Y.Z> hoặc -Part <major|minor|patch>."
}

# 2. Đọc và xác thực version hiện tại theo chuẩn 0..99
$versionFile = Join-Path $repoRoot $VersionFileRel
$versionRaw = [System.IO.File]::ReadAllText($versionFile, [System.Text.Encoding]::UTF8)
$match = [regex]::Match($versionRaw, '<version_read_regex>') # Ví dụ: 'var\s+Value\s*=\s*"(?<ver>[^"]+)"'
if (-not $match.Success) {
    throw "Không đọc được version hiện tại từ $VersionFileRel"
}
$currentSV = Parse-StrictSemVer -Raw $match.Groups["ver"].Value
$CurrentVersion = $currentSV.String

# 3. Tính và xác thực version đích theo chuẩn 0..99
$targetSV = Get-TargetSemVer -CurrentSV $currentSV -RequestedVersion $Version -RequestedPart $Part
$NewVersion = $targetSV.String

# 4. Chặn lùi số / giữ nguyên version vô điều kiện (kể cả khi truyền -AllowVersionJump)
if ((Compare-StrictSemVer -A $targetSV -B $currentSV) -le 0) {
    throw "Version đích ($NewVersion) phải lớn hơn hẳn version hiện tại ($CurrentVersion). Cấm giữ nguyên hoặc lùi version kể cả khi có -AllowVersionJump."
}

# 5. Cổng khóa bước nhảy tuần tự vs cờ -AllowVersionJump
$expectedNext = Get-NextSequentialVersion -CurrentSV $currentSV
$isVersionJump = ($targetSV.String -cne $expectedNext.String)
if ($isVersionJump) {
    if (-not $AllowVersionJump) {
        throw "VERSION JUMP BLOCKED: không được nhảy từ '$CurrentVersion' sang '$NewVersion' (bước tuần tự kế tiếp là '$($expectedNext.String)'). Chỉ được truyền -AllowVersionJump khi có chỉ thị trực tiếp từ Owner."
    }
    Write-Host "[WARN] EXPLICIT VERSION JUMP AUTHORIZED (-AllowVersionJump): $CurrentVersion -> $NewVersion (expected sequential: $($expectedNext.String))" -ForegroundColor Yellow
}

# Chặn commit nhầm nếu git index đang có file stage sẵn từ trước
if (-not $NoCommit) {
    $staged = @(& git diff --cached --name-only)
    if ($LASTEXITCODE -ne 0) {
        throw "git diff --cached thất bại với exit code $LASTEXITCODE"
    }
    if ($staged.Count -gt 0) {
        throw "Từ chối bump version khi git index đang có sẵn thay đổi được stage ($($staged -join ', ')). Hãy unstage/commit trước hoặc truyền -NoCommit."
    }
}

Write-Host ">>> [1/5] Kiểm tra $ChangelogRel và marker trong README cho version $NewVersion..." -ForegroundColor Cyan
Assert-ChangelogEntry -NewVersion $NewVersion
Assert-ReadmeMarkers

Write-Host ">>> [2/5] Cập nhật $VersionFileRel ($CurrentVersion -> $NewVersion)..." -ForegroundColor Cyan
Update-VersionFile -NewVersion $NewVersion

Write-Host ">>> [3/5] Đồng bộ các file README và tài nguyên (<sync_command>)..." -ForegroundColor Cyan
& (Join-Path $PSScriptRoot "build_windows.ps1") -SyncOnly
if ($LASTEXITCODE -ne 0) {
    throw "Bước đồng bộ version thất bại với exit code $LASTEXITCODE"
}

if (-not $SkipTests) {
    Write-Host ">>> [4/5] Chạy toàn bộ bộ test (<test_command>)..." -ForegroundColor Cyan
    <test_command>
    if ($LASTEXITCODE -ne 0) {
        throw "Bộ test thất bại trong quá trình bump version"
    }
} else {
    Write-Host ">>> [4/5] Bỏ qua bộ test (-SkipTests)." -ForegroundColor Yellow
}

if (-not $NoCommit) {
    Write-Host ">>> [5/5] Stage và commit các file version release..." -ForegroundColor Cyan
    & git add -- @FilesToStage
    if ($LASTEXITCODE -ne 0) { throw "git add thất bại cho các file đã bump" }
    & git commit -m "chore(release): bump version to $NewVersion"
    if ($LASTEXITCODE -ne 0) { throw "git commit thất bại" }
    Write-Host ">>> Đã bump và commit thành công: $CurrentVersion -> $NewVersion" -ForegroundColor Green
} else {
    Write-Host ">>> [5/5] Bỏ qua git commit (-NoCommit). Đã bump: $CurrentVersion -> $NewVersion" -ForegroundColor Green
}
```
