# Script Mẫu: `updater/publish_release_github.ps1`

Dùng mẫu này khi **Owner yêu cầu** tạo mới hoặc chuẩn hóa `updater/publish_release_github.ps1` để xuất bản GitHub Release công khai theo quy trình atomic có **Cổng Chống Bypass 2 Nguồn** (`change.md` fail-fast + GitHub `releases/latest`), khóa biên `0..99`, cờ `-AllowVersionJump`, và chuẩn tên gói `<app_name>-<Version>-<os>-<arch>.<ext>` (Windows: `<app_name>-$Version-windows-amd64.msi`).

## Bảng thông số cần tùy chỉnh theo repo

| Placeholder | Ý nghĩa |
| :--- | :--- |
| `<app_name>` | Tên ứng dụng hoặc tên sản phẩm |
| `<release_repo>` | Repo GitHub đích dạng `<user>/<repo-releases>` |
| `<target_branch>` | Nhánh mặc định trên `<release_repo>` (ví dụ `main`) |
| `<version_file>` | Đường dẫn tương đối tới file lưu version của repo |
| `<version_read_regex>` | Regex có named group `(?<ver>[^"]+)` để trích chuỗi version và đưa qua `Parse-StrictSemVer` (ví dụ `var\s+Value\s*=\s*"(?<ver>[^"]+)"`) |
| `<changelog_file>` | Đường dẫn file changelog (ví dụ `change.md` hoặc `CHANGELOG.md`) |
| `<binary_path_template>` | Đường dẫn tương đối tới binary đã biên dịch (ví dụ `dist/bin/<binary_name>`) |
| `<package_filename_template>` | Tên file gói cài đặt phát hành đúng chuẩn OS (ví dụ `<app_name>-$Version-windows-amd64.msi`) |
| `<build_script_rel>` | Đường dẫn script build được gọi nếu thiếu artifact (ví dụ `scripts/build_windows.ps1`) |

## Mã script mẫu (`updater/publish_release_github.ps1`)

```powershell
# LƯU Ý: Đây là script mẫu, khi viết script cho repo theo yêu cầu của Owner thì cần thay đổi thông số cho phù hợp.
# updater/publish_release_github.ps1
# Script mẫu xuất bản GitHub Release công khai atomic cho <app_name> với Cổng chống bypass 2 nguồn (change.md + releases/latest)
# Target Repository: https://github.com/<release_repo>

param(
    [string]$Repo = "<release_repo>",
    [string]$TargetBranch = "<target_branch>",
    [switch]$SkipBuild,
    [switch]$DryRun,
    [switch]$AllowVersionJump,
    [string]$ReleaseNotes
)

[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$OutputEncoding = [System.Text.Encoding]::UTF8
$ErrorActionPreference = "Stop"

$repoRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot ".."))
Set-Location -LiteralPath $repoRoot
$utf8NoBom = New-Object System.Text.UTF8Encoding($false)

# Cấu hình thông số riêng của repo
$AppName        = "<app_name>"
$VersionFileRel = "<version_file>"
$ChangelogRel   = "<changelog_file>"
$BuildScriptRel = "<build_script_rel>"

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

function Get-AppVersionFromSource {
    $versionFile = Join-Path $repoRoot $VersionFileRel
    if (-not (Test-Path -LiteralPath $versionFile -PathType Leaf)) {
        throw "Thiếu file version: $versionFile"
    }
    $versionRaw = [System.IO.File]::ReadAllText($versionFile, [System.Text.Encoding]::UTF8)
    $verMatch = [regex]::Match($versionRaw, '<version_read_regex>') # Ví dụ: 'var\s+Value\s*=\s*"(?<ver>[^"]+)"'
    if (-not $verMatch.Success) {
        throw "Không đọc được khai báo version từ $VersionFileRel"
    }
    return Parse-StrictSemVer -Raw $verMatch.Groups["ver"].Value
}

# Nguồn 1: Đọc mục version liền trước từ changelog (chống chèn đáy & chống trùng tiêu đề)
function Get-PreviousChangelogVersion {
    param([string]$CurrentVersion)
    $changePath = Join-Path $repoRoot $ChangelogRel
    if (-not (Test-Path -LiteralPath $changePath -PathType Leaf)) {
        throw "Thiếu file $ChangelogRel ở thư mục gốc repo."
    }
    $lines = [System.IO.File]::ReadAllLines($changePath, [System.Text.Encoding]::UTF8)
    $headings = New-Object System.Collections.Generic.List[string]
    foreach ($line in $lines) {
        $m = [regex]::Match($line, '^## \[Version (?<ver>[^\]]+)\](?:\s*-\s*.*)?$')
        if ($m.Success) {
            $headings.Add($m.Groups["ver"].Value.Trim())
        }
    }
    $matchesCurrent = @($headings | Where-Object { $_ -ceq $CurrentVersion })
    if ($matchesCurrent.Count -eq 0) {
        throw "$ChangelogRel không có mục '## [Version $CurrentVersion]'."
    }
    if ($matchesCurrent.Count -gt 1) {
        throw "$ChangelogRel chứa tiêu đề bị lặp '## [Version $CurrentVersion]' ($($matchesCurrent.Count) lần)."
    }
    if ($headings[0] -cne $CurrentVersion) {
        throw "CỔNG CHỐNG CHÈN ĐÁY: '## [Version $CurrentVersion]' phải là mục version nằm trên cùng trong $ChangelogRel (hiện mục đầu là '$($headings[0])')."
    }
    if ($headings.Count -eq 1) {
        return $null
    }
    return Parse-StrictSemVer -Raw $headings[1]
}

function Assert-ChangelogVersionJumpGuard {
    param(
        [PSCustomObject]$TargetSV,
        [switch]$AllowVersionJump
    )
    $prevSV = Get-PreviousChangelogVersion -CurrentVersion $TargetSV.String
    if ($null -eq $prevSV) {
        Write-Host ">>> [Version Guard - Source 1] $ChangelogRel chỉ có 1 mục duy nhất (first release v$($TargetSV.String))." -ForegroundColor Gray
        return
    }
    if ((Compare-StrictSemVer -A $TargetSV -B $prevSV) -le 0) {
        throw "VERSION GUARD FAILED [Source 1 - $ChangelogRel]: version phát hành '$($TargetSV.String)' phải lớn hơn hẳn mục liền trước '$($prevSV.String)' (cấm lùi/trùng kể cả có -AllowVersionJump)."
    }
    $expectedNext = Get-NextSequentialVersion -CurrentSV $prevSV
    if ($TargetSV.String -cne $expectedNext.String) {
        if (-not $AllowVersionJump) {
            throw "VERSION JUMP BLOCKED [Source 1 - $ChangelogRel]: phát hiện bước nhảy từ '$($prevSV.String)' sang '$($TargetSV.String)' (tuần tự kế tiếp là '$($expectedNext.String)'). Chỉ được truyền -AllowVersionJump khi Owner ra lệnh trực tiếp."
        }
        Write-Host "[WARN] EXPLICIT VERSION JUMP AUTHORIZED (-AllowVersionJump) [Source 1 - $ChangelogRel]: $($prevSV.String) -> $($TargetSV.String) (expected sequential: $($expectedNext.String))" -ForegroundColor Yellow
    }
}

# Nguồn 2: Đọc bản release live mới nhất trên GitHub Releases (404 = first release, lỗi khác fail-closed)
function Get-LatestLiveReleaseVersion {
    param([string]$TargetRepo)
    $prevEap = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        $rawOut = @(& gh api "repos/$TargetRepo/releases/latest" --jq .tag_name 2>&1)
        $apiExit = $LASTEXITCODE
    }
    finally {
        $ErrorActionPreference = $prevEap
    }
    $joined = ($rawOut -join " ").Trim()
    if ($apiExit -ne 0) {
        if ($joined -match '(?i)(HTTP\s+404|\b404\b|Not Found)') {
            return $null
        }
        throw "VERSION GUARD FAILED [Source 2 - GitHub Live]: không truy vấn được releases/latest trên '$TargetRepo' (exit $apiExit): $joined"
    }
    if ([string]::IsNullOrWhiteSpace($joined)) {
        throw "VERSION GUARD FAILED [Source 2 - GitHub Live]: releases/latest trên '$TargetRepo' trả về tag_name rỗng."
    }
    $cleanTag = $joined -replace '^[vV]', ''
    return Parse-StrictSemVer -Raw $cleanTag
}

function Assert-RemoteReleaseVersionJumpGuard {
    param(
        [string]$TargetRepo,
        [PSCustomObject]$TargetSV,
        [switch]$AllowVersionJump
    )
    $liveSV = Get-LatestLiveReleaseVersion -TargetRepo $TargetRepo
    if ($null -eq $liveSV) {
        Write-Host ">>> [Version Guard - Source 2] Chưa có bản release live nào trên $TargetRepo (HTTP 404 - first release)." -ForegroundColor Gray
        return
    }
    $cmp = Compare-StrictSemVer -A $TargetSV -B $liveSV
    if ($cmp -lt 0) {
        throw "VERSION GUARD FAILED [Source 2 - GitHub Live]: version phát hành '$($TargetSV.String)' nhỏ hơn bản live hiện tại '$($liveSV.String)' trên $TargetRepo (cấm lùi số tuyệt đối kể cả có -AllowVersionJump)."
    }
    if ($cmp -eq 0) {
        Write-Host ">>> [Version Guard - Source 2] Version '$($TargetSV.String)' khớp bản live hiện tại (đi qua Jump Gate để kiểm tra idempotent/immutability)." -ForegroundColor Gray
        return
    }
    $expectedNext = Get-NextSequentialVersion -CurrentSV $liveSV
    if ($TargetSV.String -cne $expectedNext.String) {
        if (-not $AllowVersionJump) {
            throw "VERSION JUMP BLOCKED [Source 2 - GitHub Live]: phát hiện bước nhảy từ bản live '$($liveSV.String)' sang '$($TargetSV.String)' (tuần tự kế tiếp là '$($expectedNext.String)'). Chỉ được truyền -AllowVersionJump khi Owner ra lệnh trực tiếp."
        }
        Write-Host "[WARN] EXPLICIT VERSION JUMP AUTHORIZED (-AllowVersionJump) [Source 2 - GitHub Live]: $($liveSV.String) -> $($TargetSV.String) (expected sequential: $($expectedNext.String))" -ForegroundColor Yellow
    }
}

# Kiểm tra trạng thái đăng nhập gh CLI và xác nhận repo phát hành là public
function Assert-GitHubPublicRepo {
    param([string]$TargetRepo)

    $prevEap = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        $null = & gh auth status 2>&1
        $authExit = $LASTEXITCODE
    }
    finally {
        $ErrorActionPreference = $prevEap
    }
    if ($authExit -ne 0) {
        throw "GitHub CLI (gh) chưa đăng nhập. Hãy chạy 'gh auth login' trước khi publish."
    }

    $prevEap = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        $isPrivateRaw = (& gh repo view $TargetRepo --json isPrivate --jq .isPrivate 2>&1)
        $viewExit = $LASTEXITCODE
    }
    finally {
        $ErrorActionPreference = $prevEap
    }
    if ($viewExit -ne 0 -or [string]::IsNullOrWhiteSpace("$isPrivateRaw")) {
        throw "Không kiểm tra được quyền hiển thị của repo '$TargetRepo': $isPrivateRaw"
    }
    $isPrivate = ("$isPrivateRaw").Trim().ToLowerInvariant()
    if ($isPrivate -ne "false") {
        throw "CỔNG BẢO MẬT: Repo đích '$TargetRepo' đang ở trạng thái private hoặc không công khai (isPrivate=$isPrivate). Từ chối publish."
    }
}

# Trích xuất đúng mục release notes của [Version X.Y.Z] từ changelog
function Get-ChangeLogSection {
    param([string]$Version)
    $changePath = Join-Path $repoRoot $ChangelogRel
    if (-not (Test-Path -LiteralPath $changePath)) {
        throw "Thiếu file $ChangelogRel ở thư mục gốc repo."
    }
    $lines = [System.IO.File]::ReadAllLines($changePath, [System.Text.Encoding]::UTF8)
    $escaped = [regex]::Escape($Version)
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
        throw "$ChangelogRel không có mục '## [Version $Version]'."
    }
    $body = ($bodyLines.ToArray() -join "`n").Trim()
    $body = [regex]::Replace($body, '(?m)(?:\r?\n)*^---\s*$', '').Trim()
    if ([string]::IsNullOrWhiteSpace($body)) {
        throw "Nội dung mục '## [Version $Version]' trong $ChangelogRel đang rỗng."
    }
    return $body
}

# Kiểm tra gói cài đặt (<app_name>-$Version-windows-amd64.msi), binary --version và đối chiếu SHA-256 trong checksums.txt
function Assert-ArtifactIntegrity {
    param(
        [string]$Version,
        [switch]$NoBuild
    )
    $pkgName      = "<package_filename_template>" # Ví dụ: "<app_name>-$Version-windows-amd64.msi"
    $pkgPath      = Join-Path $repoRoot "dist/bin/$pkgName"
    $checksumPath = Join-Path $repoRoot "dist/bin/checksums.txt"
    $binaryPath   = Join-Path $repoRoot "<binary_path_template>"

    $missing = (-not (Test-Path -LiteralPath $pkgPath)) -or (-not (Test-Path -LiteralPath $checksumPath)) -or (-not (Test-Path -LiteralPath $binaryPath))
    if ($missing) {
        if ($NoBuild) {
            throw "Thiếu artifact build ($pkgPath, $checksumPath hoặc $binaryPath) trong khi đã truyền -SkipBuild."
        }
        Write-Host ">>> Tự động build artifact qua $BuildScriptRel..." -ForegroundColor Cyan
        & (Join-Path $repoRoot $BuildScriptRel)
        if ($LASTEXITCODE -ne 0) {
            throw "$BuildScriptRel thất bại với exit code $LASTEXITCODE"
        }
    }

    $reportedVer = (& $binaryPath --version).Trim()
    if ($reportedVer -ne "$AppName $Version") {
        throw "Binary không khớp version: '$binaryPath --version' trả về '$reportedVer', kỳ vọng '$AppName $Version'."
    }

    $checksumRaw = [System.IO.File]::ReadAllText($checksumPath, [System.Text.Encoding]::UTF8).Trim()
    $expectedMatch = [regex]::Match($checksumRaw, "^(?<hash>[0-9a-f]{64})  $([regex]::Escape($pkgName))$")
    if (-not $expectedMatch.Success) {
        throw "Sai định dạng checksums.txt: '$checksumRaw' (kỳ vọng '<64-hex>  $pkgName')"
    }
    $recordedHash = $expectedMatch.Groups["hash"].Value
    $actualHash = (Get-FileHash -LiteralPath $pkgPath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actualHash -ne $recordedHash) {
        throw "Lệch mã băm SHA-256 cho ${pkgName}: checksums.txt ghi $recordedHash, thực tế là $actualHash"
    }

    return @{
        PackagePath  = $pkgPath
        ChecksumPath = $checksumPath
        BinaryPath   = $binaryPath
        Sha256       = $actualHash
    }
}

# Tạo orphan commit chỉ chứa danh sách file công khai (Zero-Code) và đẩy nhánh + tag lên repo phát hành
function Publish-ZeroCodeOrphanTree {
    param(
        [string]$TargetRepo,
        [string]$Branch,
        [string]$Version,
        [switch]$IsDryRun
    )

    # Bổ sung các asset hình ảnh/sơ đồ tĩnh được README*.md tham chiếu qua đường dẫn tương đối vào $allowedFiles nếu có (ví dụ: "<diagram_image>.svg")
    $allowedFiles = @("LICENSE", "README.md", "README_EN.md", "README_VN.md", $ChangelogRel)
    foreach ($rel in $allowedFiles) {
        $full = Join-Path $repoRoot $rel
        if (-not (Test-Path -LiteralPath $full) -or (Get-Item -LiteralPath $full).Length -le 0) {
            throw "Thiếu hoặc rỗng file Zero-Code bắt buộc: $rel"
        }
    }

    $gitDir = (git rev-parse --git-dir).Trim()
    $tempIndex = Join-Path $gitDir ("temp_zerocode_index_" + [Guid]::NewGuid().ToString("N"))
    $prevIndex = $env:GIT_INDEX_FILE

    try {
        $env:GIT_INDEX_FILE = $tempIndex
        $prevEap = $ErrorActionPreference
        $ErrorActionPreference = "Continue"
        try {
            & git read-tree --empty 2>$null
            if ($LASTEXITCODE -ne 0) { throw "git read-tree --empty thất bại" }

            & git add -- @allowedFiles 2>$null
            if ($LASTEXITCODE -ne 0) { throw "git add thất bại cho whitelist Zero-Code" }

            $staged = @(& git ls-files)
            if ($LASTEXITCODE -ne 0) { throw "git ls-files thất bại" }
        }
        finally {
            $ErrorActionPreference = $prevEap
        }

        $expectedSorted = ($allowedFiles | Sort-Object) -join "|"
        $actualSorted = ($staged | ForEach-Object { $_.Trim() } | Where-Object { $_ -ne "" } | Sort-Object) -join "|"
        if ($staged.Count -ne $allowedFiles.Count -or $actualSorted -ne $expectedSorted) {
            throw "VI PHẠM WHITELIST ZERO-CODE: các file được stage [$actualSorted] không khớp [$expectedSorted]"
        }

        $cleanTree = (& git write-tree).Trim()
        if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($cleanTree)) { throw "git write-tree thất bại" }

        $cleanCommit = (& git commit-tree $cleanTree -m "Release v$Version").Trim()
        if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($cleanCommit)) { throw "git commit-tree thất bại" }
    }
    finally {
        if ($prevIndex) { $env:GIT_INDEX_FILE = $prevIndex } else { Remove-Item env:GIT_INDEX_FILE -WhatIf:$false -ErrorAction SilentlyContinue }
        foreach ($candidate in @($tempIndex, "$tempIndex.lock")) {
            if ($candidate -and (Test-Path -LiteralPath $candidate)) { Remove-Item -LiteralPath $candidate -Force -WhatIf:$false -ErrorAction SilentlyContinue }
        }
    }

    $remoteUrl = "https://github.com/$TargetRepo.git"
    if ($IsDryRun) {
        Write-Host "[DryRun] Đã kiểm chứng Zero-Code orphan commit: $cleanCommit (files: $($allowedFiles -join ', '))" -ForegroundColor Green
        Write-Host "[DryRun] Dự kiến push nhánh: git push --force $remoteUrl ${cleanCommit}:refs/heads/${Branch}" -ForegroundColor DarkCyan
        Write-Host "[DryRun] Dự kiến push tag:   git push --force $remoteUrl ${cleanCommit}:refs/tags/v${Version}" -ForegroundColor DarkCyan
        return $cleanCommit
    }

    & git push --force $remoteUrl "${cleanCommit}:refs/heads/${Branch}"
    if ($LASTEXITCODE -ne 0) { throw "Push nhánh orphan $Branch tới $remoteUrl thất bại" }

    & git push --force $remoteUrl "${cleanCommit}:refs/tags/v${Version}"
    if ($LASTEXITCODE -ne 0) { throw "Push tag v$Version tới $remoteUrl thất bại" }

    return $cleanCommit
}

# Tạo bản draft release -> xóa asset trùng/lỗi thời -> upload asset -> verify đủ asset -> chuyển public (draft=false)
function Publish-AtomicDraftRelease {
    param(
        [string]$TargetRepo,
        [string]$Version,
        [string]$NotesBody,
        [string]$PackagePath,
        [string]$ChecksumPath,
        [bool]$ExistingDraft,
        [switch]$IsDryRun
    )

    $changePath = Join-Path $repoRoot $ChangelogRel
    $pkgName = [System.IO.Path]::GetFileName($PackagePath)

    if ($IsDryRun) {
        Write-Host "[DryRun] Dự kiến GitHub Release: v$Version trên $TargetRepo (existingDraft=$ExistingDraft)" -ForegroundColor DarkCyan
        Write-Host "[DryRun] Dự kiến 3 assets: $pkgName, checksums.txt, $ChangelogRel" -ForegroundColor DarkCyan
        return
    }

    $tmpDir = Join-Path $repoRoot ".tmp"
    New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null
    $notesFile = Join-Path $tmpDir ("release_notes_v" + $Version + "_" + [Guid]::NewGuid().ToString("N") + ".md")

    try {
        [System.IO.File]::WriteAllText($notesFile, $NotesBody + "`n", $utf8NoBom)

        if (-not $ExistingDraft) {
            & gh release create "v$Version" --repo $TargetRepo --draft --verify-tag --title "$AppName v$Version" --notes-file $notesFile
        } else {
            & gh release edit "v$Version" --repo $TargetRepo --draft=true --title "$AppName v$Version" --notes-file $notesFile
        }
        if ($LASTEXITCODE -ne 0) { throw "gh release create/edit thất bại cho v$Version" }

        # Dọn sạch các asset cũ/xung đột nếu đang cập nhật lại một draft release có sẵn
        $prevEap = $ErrorActionPreference
        $ErrorActionPreference = "Continue"
        try {
            $assetLines = @(& gh release view "v$Version" --repo $TargetRepo --json assets --jq '.assets[].name' 2>$null)
        }
        finally {
            $ErrorActionPreference = $prevEap
        }

        $cleanupNames = @($pkgName, "checksums.txt", $ChangelogRel)
        foreach ($existingName in $assetLines) {
            $trimmed = ("$existingName").Trim()
            if ($trimmed -and ($cleanupNames -contains $trimmed)) {
                Write-Host ">>> Xóa release asset cũ/trùng: $trimmed" -ForegroundColor Yellow
                & gh release delete-asset "v$Version" $trimmed --repo $TargetRepo --yes
                if ($LASTEXITCODE -ne 0) { throw "Xóa asset $trimmed trên v$Version thất bại" }
            }
        }

        & gh release upload "v$Version" $PackagePath $ChecksumPath $changePath --repo $TargetRepo --clobber
        if ($LASTEXITCODE -ne 0) { throw "gh release upload thất bại cho v$Version" }

        $uploadedAssets = @(& gh release view "v$Version" --repo $TargetRepo --json assets --jq '.assets[].name')
        foreach ($reqAsset in @($pkgName, "checksums.txt", $ChangelogRel)) {
            if (-not ($uploadedAssets -contains $reqAsset)) {
                throw "Kiểm tra sau upload thất bại: thiếu asset '$reqAsset' trên release v$Version"
            }
        }

        & gh release edit "v$Version" --repo $TargetRepo --draft=false
        if ($LASTEXITCODE -ne 0) { throw "Chuyển draft=false trên release v$Version thất bại" }
    }
    finally {
        if ($notesFile -and (Test-Path -LiteralPath $notesFile)) { Remove-Item -LiteralPath $notesFile -Force -WhatIf:$false -ErrorAction SilentlyContinue }
    }
}

# Đọc version chuẩn tắc 0..99 và chạy Nguồn 1 fail-fast ngay từ đầu (trước mọi bước build)
$VersionSV = Get-AppVersionFromSource
$Version = $VersionSV.String
Assert-ChangelogVersionJumpGuard -TargetSV $VersionSV -AllowVersionJump:$AllowVersionJump

Write-Host ">>> [1/5] Kiểm tra đăng nhập GitHub, trạng thái public và Nguồn 2 (releases/latest) của $Repo..." -ForegroundColor Cyan
Assert-GitHubPublicRepo -TargetRepo $Repo
Assert-RemoteReleaseVersionJumpGuard -TargetRepo $Repo -TargetSV $VersionSV -AllowVersionJump:$AllowVersionJump

Write-Host ">>> [2/5] Trích xuất release notes [Version $Version] từ $ChangelogRel..." -ForegroundColor Cyan
$extractedNotes = Get-ChangeLogSection -Version $Version
$finalNotes = if (-not [string]::IsNullOrWhiteSpace($ReleaseNotes)) { $ReleaseNotes.Trim() } else { $extractedNotes }

Write-Host ">>> [3/5] Kiểm tra toàn vẹn artifact và SHA-256 (v$Version)..." -ForegroundColor Cyan
$artifacts = Assert-ArtifactIntegrity -Version $Version -NoBuild:$SkipBuild

# Kiểm tra trước xem tag v$Version đã phát hành live chưa trước khi mutating refs
$prevEap = $ErrorActionPreference
$ErrorActionPreference = "Continue"
try {
    $draftOut = (& gh release view "v$Version" --repo $Repo --json isDraft --jq .isDraft 2>$null)
    $relViewExit = $LASTEXITCODE
}
finally {
    $ErrorActionPreference = $prevEap
}

$existingDraft = $false
if ($relViewExit -eq 0 -and (-not [string]::IsNullOrWhiteSpace("$draftOut"))) {
    if (("$draftOut").Trim().ToLowerInvariant() -eq "false") {
        throw "Release v$Version đã được publish công khai (isDraft=false) trên $Repo. Hãy bump version trước khi phát hành bản mới."
    }
    $existingDraft = $true
}

Write-Host ">>> [4/5] Chuẩn bị Zero-Code orphan commit cho $Repo/$TargetBranch..." -ForegroundColor Cyan
$null = Publish-ZeroCodeOrphanTree -TargetRepo $Repo -Branch $TargetBranch -Version $Version -IsDryRun:$DryRun

Write-Host ">>> [5/5] Thực thi quy trình GitHub Release atomic (v$Version)..." -ForegroundColor Cyan
Publish-AtomicDraftRelease `
    -TargetRepo $Repo `
    -Version $Version `
    -NotesBody $finalNotes `
    -PackagePath $artifacts.PackagePath `
    -ChecksumPath $artifacts.ChecksumPath `
    -ExistingDraft $existingDraft `
    -IsDryRun:$DryRun
```
