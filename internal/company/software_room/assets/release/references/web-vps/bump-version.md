# Script Mẫu (`web-vps`): `scripts/bump_version.ps1`

Dùng mẫu này khi **Owner yêu cầu** tạo hoặc chuẩn hóa `scripts/bump_version.ps1` cho nhánh **`web-vps`**. Bảo toàn nguyên vẹn khóa `0..99`, tự cuốn Base-100, `-AllowVersionJump`, Cổng 2 nguồn (`change.md` + `git ls-remote --tags`), và tạo **local annotated tag `vX.Y.Z`** (chưa push; chỉ push sau khi `deploy_vps.ps1` PASS).

## Placeholder cần thay theo repo

| Placeholder | Ý nghĩa |
| :--- | :--- |
| `<app_name>` | Tên ứng dụng web |
| `<version_file>` | File version nguồn (ví dụ `package.json`, `internal/version/version.go`, `VERSION`) |
| `<version_read_regex>` | Regex có named group `(?<ver>[^"]+)` đọc chuỗi version hiện tại |
| `<version_replace_pattern>` | Regex có capture group `(${1}...${2})` để cập nhật version mới |
| `<changelog_file>` | Đường dẫn file changelog (mặc định `change.md`) |
| `<test_command>` | Lệnh chạy bộ test của repo (ví dụ `npm test`, `go test ./... -count=1`) |

## Mã script mẫu (`scripts/bump_version.ps1`)

```powershell
# scripts/bump_version.ps1 (nhánh web-vps)
param(
    [string]$Version,
    [ValidateSet("major", "minor", "patch")]
    [string]$Part,
    [string]$Remote = "origin",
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

$VersionFileRel = "<version_file>"
$ChangelogRel   = "<changelog_file>"
$FilesToStage   = @($VersionFileRel, $ChangelogRel) # Thêm file đồng bộ version nếu có (vd package-lock.json)

$StrictVersion99Pattern = '^(?<maj>0|[1-9][0-9]?)\.(?<min>0|[1-9][0-9]?)\.(?<pat>0|[1-9][0-9]?)$'

function Parse-StrictSemVer {
    param([string]$Raw)
    if ([string]::IsNullOrWhiteSpace($Raw)) { throw "Version rỗng: bắt buộc X.Y.Z (0..99, không số 0 dẫn đầu)." }
    $m = [regex]::Match($Raw, $StrictVersion99Pattern)
    if (-not $m.Success) { throw "Version '$Raw' không hợp lệ: bắt buộc X.Y.Z (0..99, không số 0 dẫn đầu, không tiền tố 'v')." }
    $maj = [int]$m.Groups["maj"].Value; $min = [int]$m.Groups["min"].Value; $pat = [int]$m.Groups["pat"].Value
    return [PSCustomObject]@{ Major = $maj; Minor = $min; Patch = $pat; String = "$maj.$min.$pat" }
}

function Compare-StrictSemVer {
    param([PSCustomObject]$A, [PSCustomObject]$B)
    if ($A.Major -ne $B.Major) { return [System.Math]::Sign($A.Major - $B.Major) }
    if ($A.Minor -ne $B.Minor) { return [System.Math]::Sign($A.Minor - $B.Minor) }
    if ($A.Patch -ne $B.Patch) { return [System.Math]::Sign($A.Patch - $B.Patch) }
    return 0
}

function Get-NextSequentialVersion {
    param([PSCustomObject]$CurrentSV)
    $maj = $CurrentSV.Major; $min = $CurrentSV.Minor; $pat = $CurrentSV.Patch
    if ($pat -lt 99) { $pat++ }
    elseif ($min -lt 99) { $min++; $pat = 0 }
    elseif ($maj -lt 99) { $maj++; $min = 0; $pat = 0 }
    else { throw "Version đã chạm trần 99.99.99; không thể tăng thêm." }
    return Parse-StrictSemVer -Raw "$maj.$min.$pat"
}

function Get-TargetSemVer {
    param([PSCustomObject]$CurrentSV, [string]$RequestedVersion, [string]$RequestedPart)
    if (-not [string]::IsNullOrWhiteSpace($RequestedPart)) {
        switch ($RequestedPart) {
            "patch" { return Get-NextSequentialVersion -CurrentSV $CurrentSV }
            "minor" {
                if ($CurrentSV.Minor -ge 99) { throw "Minor đã chạm trần 99." }
                return Parse-StrictSemVer -Raw "$($CurrentSV.Major).$($CurrentSV.Minor + 1).0"
            }
            "major" {
                if ($CurrentSV.Major -ge 99) { throw "Major đã chạm trần 99." }
                return Parse-StrictSemVer -Raw "$($CurrentSV.Major + 1).0.0"
            }
            default { throw "Không hỗ trợ -Part $RequestedPart" }
        }
    }
    return Parse-StrictSemVer -Raw ($RequestedVersion.Trim())
}

# Nguồn 1: Kiểm tra mục version ở ĐẦU change.md, có nội dung, không lặp tiêu đề
function Get-PreviousChangelogVersion {
    param([string]$NewVersion)
    $changePath = Join-Path $repoRoot $ChangelogRel
    if (-not (Test-Path -LiteralPath $changePath -PathType Leaf)) { throw "Thiếu $ChangelogRel." }
    $lines = [System.IO.File]::ReadAllLines($changePath, [System.Text.Encoding]::UTF8)
    $headings = New-Object System.Collections.Generic.List[string]
    foreach ($line in $lines) {
        $m = [regex]::Match($line, '^## \[Version (?<ver>[^\]]+)\](?:\s*-\s*.*)?$')
        if ($m.Success) { $headings.Add($m.Groups["ver"].Value.Trim()) }
    }
    $matchesTarget = @($headings | Where-Object { $_ -ceq $NewVersion })
    if ($matchesTarget.Count -eq 0) { throw "$ChangelogRel thiếu mục '## [Version $NewVersion]'." }
    if ($matchesTarget.Count -gt 1) { throw "$ChangelogRel bị lặp tiêu đề '## [Version $NewVersion]'." }
    if ($headings[0] -cne $NewVersion) { throw "CỔNG CHỐNG CHÈN ĐÁY: '## [Version $NewVersion]' phải nằm trên cùng trong $ChangelogRel (hiện đầu là '$($headings[0])')." }
    if ($headings.Count -eq 1) { return $null }
    return Parse-StrictSemVer -Raw $headings[1]
}

function Assert-ChangelogEntry {
    param([string]$NewVersion)
    $lines = [System.IO.File]::ReadAllLines((Join-Path $repoRoot $ChangelogRel), [System.Text.Encoding]::UTF8)
    $headerRegex = "^## \[Version $([regex]::Escape($NewVersion))\](?:\s*-\s*.*)?$"
    $inSec = $false; $body = New-Object System.Collections.Generic.List[string]
    foreach ($line in $lines) {
        if (-not $inSec) { if ($line -match $headerRegex) { $inSec = $true } }
        else { if ($line -match '^## \[Version ') { break }; $body.Add($line) }
    }
    $text = [regex]::Replace(($body.ToArray() -join "`n").Trim(), '(?m)(?:\r?\n)*^---\s*$', '').Trim()
    if ([string]::IsNullOrWhiteSpace($text)) { throw "Mục '## [Version $NewVersion]' trong $ChangelogRel đang rỗng." }
}

function Assert-ChangelogVersionJumpGuard {
    param([PSCustomObject]$TargetSV, [switch]$AllowVersionJump)
    $prevSV = Get-PreviousChangelogVersion -NewVersion $TargetSV.String
    if ($null -eq $prevSV) { return }
    if ((Compare-StrictSemVer -A $TargetSV -B $prevSV) -le 0) {
        throw "VERSION GUARD FAILED [Source 1 - $ChangelogRel]: '$($TargetSV.String)' phải lớn hơn '$($prevSV.String)'."
    }
    $expected = Get-NextSequentialVersion -CurrentSV $prevSV
    if ($TargetSV.String -cne $expected.String) {
        if (-not $AllowVersionJump) {
            throw "VERSION JUMP BLOCKED [Source 1 - $ChangelogRel]: '$($prevSV.String)' -> '$($TargetSV.String)' (kế tiếp là '$($expected.String)')."
        }
        Write-Host "[WARN] EXPLICIT VERSION JUMP AUTHORIZED (-AllowVersionJump) [Source 1]: $($prevSV.String) -> $($TargetSV.String)" -ForegroundColor Yellow
    }
}

# Nguồn 2: Đọc toàn bộ tag chuẩn vX.Y.Z từ GitHub Private remote (fail-closed)
function Get-LatestRemoteTagVersion {
    param([string]$RemoteName)
    $prevEap = $ErrorActionPreference; $ErrorActionPreference = "Continue"
    try {
        $lines = @(& git ls-remote --tags $RemoteName 2>&1)
        $code = $LASTEXITCODE
    } finally { $ErrorActionPreference = $prevEap }
    if ($code -ne 0) { throw "VERSION GUARD FAILED [Source 2 - Git Remote]: 'git ls-remote --tags $RemoteName' thất bại (exit $code): $($lines -join ' ')" }

    $tagRx = '^refs/tags/v(?<ver>(?:0|[1-9][0-9]?)\.(?:0|[1-9][0-9]?)\.(?:0|[1-9][0-9]?))$'
    $latest = $null; $existing = @{}
    foreach ($l in $lines) {
        $s = "$l".Trim()
        if ([string]::IsNullOrWhiteSpace($s)) { continue }
        $cols = $s -split '\s+'
        if ($cols.Count -lt 2) { continue }
        $ref = $cols[1]
        if ($ref.EndsWith('^{}')) { continue }
        $m = [regex]::Match($ref, $tagRx)
        if (-not $m.Success) { continue }
        $sv = Parse-StrictSemVer -Raw $m.Groups["ver"].Value
        $existing[$sv.String] = $cols[0]
        if ($null -eq $latest -or (Compare-StrictSemVer -A $sv -B $latest) -gt 0) { $latest = $sv }
    }
    return [PSCustomObject]@{ Latest = $latest; Tags = $existing }
}

function Assert-RemoteTagVersionJumpGuard {
    param([string]$RemoteName, [PSCustomObject]$TargetSV, [switch]$AllowVersionJump)
    $remoteInfo = Get-LatestRemoteTagVersion -RemoteName $RemoteName
    if ($remoteInfo.Tags.ContainsKey($TargetSV.String)) {
        throw "VERSION GUARD FAILED [Source 2 - Git Remote]: tag 'v$($TargetSV.String)' đã tồn tại trên remote '$RemoteName' (cấm trùng/ghi đè tag)."
    }
    if ($null -eq $remoteInfo.Latest) {
        Write-Host ">>> [Version Guard - Source 2] Chưa có SemVer tag nào trên '$RemoteName' (first release)." -ForegroundColor Gray
        return
    }
    if ((Compare-StrictSemVer -A $TargetSV -B $remoteInfo.Latest) -le 0) {
        throw "VERSION GUARD FAILED [Source 2 - Git Remote]: '$($TargetSV.String)' phải lớn hơn remote tag mới nhất '$($remoteInfo.Latest.String)'."
    }
    $expected = Get-NextSequentialVersion -CurrentSV $remoteInfo.Latest
    if ($TargetSV.String -cne $expected.String) {
        if (-not $AllowVersionJump) {
            throw "VERSION JUMP BLOCKED [Source 2 - Git Remote]: '$($remoteInfo.Latest.String)' -> '$($TargetSV.String)' (kế tiếp là '$($expected.String)')."
        }
        Write-Host "[WARN] EXPLICIT VERSION JUMP AUTHORIZED (-AllowVersionJump) [Source 2]: $($remoteInfo.Latest.String) -> $($TargetSV.String)" -ForegroundColor Yellow
    }
}

$hasVersion = -not [string]::IsNullOrWhiteSpace($Version); $hasPart = -not [string]::IsNullOrWhiteSpace($Part)
if ($hasVersion -eq $hasPart) { throw "Chỉ truyền đúng một trong hai: -Version <X.Y.Z> hoặc -Part <major|minor|patch>." }

$versionFile = Join-Path $repoRoot $VersionFileRel
$versionRaw = [System.IO.File]::ReadAllText($versionFile, [System.Text.Encoding]::UTF8)
$match = [regex]::Match($versionRaw, '<version_read_regex>')
if (-not $match.Success) { throw "Không đọc được version từ $VersionFileRel" }
$currentSV = Parse-StrictSemVer -Raw $match.Groups["ver"].Value
$targetSV  = Get-TargetSemVer -CurrentSV $currentSV -RequestedVersion $Version -RequestedPart $Part
$NewVersion = $targetSV.String

if ((Compare-StrictSemVer -A $targetSV -B $currentSV) -le 0) {
    throw "Version đích ($NewVersion) phải lớn hơn hẳn version hiện tại ($($currentSV.String))."
}
$expectedNext = Get-NextSequentialVersion -CurrentSV $currentSV
if ($targetSV.String -cne $expectedNext.String) {
    if (-not $AllowVersionJump) {
        throw "VERSION JUMP BLOCKED: '$($currentSV.String)' -> '$NewVersion' (kế tiếp là '$($expectedNext.String)'). Chỉ truyền -AllowVersionJump khi Owner ra lệnh."
    }
    Write-Host "[WARN] EXPLICIT VERSION JUMP AUTHORIZED (-AllowVersionJump): $($currentSV.String) -> $NewVersion" -ForegroundColor Yellow
}

if (-not $NoCommit) {
    $staged = @(& git diff --cached --name-only)
    if ($LASTEXITCODE -ne 0 -or $staged.Count -gt 0) { throw "Git index đang có file stage sẵn ($($staged -join ', ')); hãy xử lý trước hoặc dùng -NoCommit." }
    $localTagExists = @(& git tag -l "v$NewVersion")
    if ($localTagExists.Count -gt 0) { throw "Local tag 'v$NewVersion' đã tồn tại; xử lý theo Khóa biên 1 trước khi bump." }
}

Write-Host ">>> [1/4] Cổng 2 nguồn ($ChangelogRel + remote '$Remote')..." -ForegroundColor Cyan
Assert-ChangelogEntry -NewVersion $NewVersion
Assert-ChangelogVersionJumpGuard -TargetSV $targetSV -AllowVersionJump:$AllowVersionJump
Assert-RemoteTagVersionJumpGuard -RemoteName $Remote -TargetSV $targetSV -AllowVersionJump:$AllowVersionJump

Write-Host ">>> [2/4] Cập nhật $VersionFileRel ($($currentSV.String) -> $NewVersion)..." -ForegroundColor Cyan
$eol = if ($versionRaw.Contains("`r`n")) { "`r`n" } else { "`n" }
$replacePattern = '<version_replace_pattern>'
if (-not [regex]::IsMatch($versionRaw, $replacePattern)) { throw "$VersionFileRel không khớp mẫu replace." }
$updated = ([regex]::Replace($versionRaw, $replacePattern, "`${1}$NewVersion`${2}")) -replace "\r?\n", $eol
[System.IO.File]::WriteAllText($versionFile, $updated, $utf8NoBom)

if (-not $SkipTests) {
    Write-Host ">>> [3/4] Chạy bộ test (<test_command>)..." -ForegroundColor Cyan
    <test_command>
    if ($LASTEXITCODE -ne 0) { throw "Bộ test thất bại trong quá trình bump." }
} else {
    Write-Host ">>> [3/4] Bỏ qua bộ test (-SkipTests)." -ForegroundColor Yellow
}

if (-not $NoCommit) {
    Write-Host ">>> [4/4] Commit bump & tạo local annotated tag v$NewVersion (chưa push)..." -ForegroundColor Cyan
    & git add -- @FilesToStage
    if ($LASTEXITCODE -ne 0) { throw "git add thất bại" }
    & git commit -m "chore(release): bump version to $NewVersion"
    if ($LASTEXITCODE -ne 0) { throw "git commit thất bại" }
    & git tag -a "v$NewVersion" -m "Release v$NewVersion"
    if ($LASTEXITCODE -ne 0) { throw "git tag thất bại" }
    Write-Host ">>> Đã bump, commit và tạo local tag v$NewVersion (sẽ push sau khi deploy_vps.ps1 PASS)." -ForegroundColor Green
} else {
    Write-Host "[WARN] -NoCommit được bật: bỏ qua cả git commit lẫn local tag v$NewVersion để tránh gắn tag nhầm lên commit cũ." -ForegroundColor Yellow
}
```
