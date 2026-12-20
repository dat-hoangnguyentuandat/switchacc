# Script Mẫu (`web-vps`): `scripts/build_docker_vps.ps1`

Dùng mẫu này khi **Owner yêu cầu** tạo hoặc chuẩn hóa `scripts/build_docker_vps.ps1` cho nhánh **`web-vps`**. Script khóa sạch worktree, đối chiếu `HEAD == vX.Y.Z^{commit}`, tái kiểm Cổng 2 nguồn, kiểm `.dockerignore`, build bằng `docker buildx --platform linux/<arch>`, và đóng gói `.docker.tar.gz` **an toàn nhị phân trên cả PowerShell 5.1 & 7** (`docker save -o` + `.NET GZipStream`, tuyệt đối không pipe `docker save | gzip`).

## Placeholder cần thay theo repo

| Placeholder | Ý nghĩa |
| :--- | :--- |
| `<app_name>` | Tên ứng dụng / Docker image (chữ thường, ví dụ `my-web`) |
| `<version_file>` | Đường dẫn tương đối tới file version nguồn |
| `<version_read_regex>` | Regex có named group `(?<ver>[^"]+)` đọc chuỗi version |
| `<changelog_file>` | Đường dẫn file changelog (mặc định `change.md`) |
| `<test_command>` | Lệnh chạy kiểm thử trước khi build Docker image |

## Mã script mẫu (`scripts/build_docker_vps.ps1`)

```powershell
# scripts/build_docker_vps.ps1 (nhánh web-vps)
param(
    [ValidateSet("amd64", "arm64")]
    [string]$Arch = "amd64",
    [string]$Remote = "origin",
    [switch]$AllowVersionJump,
    [switch]$SkipTests
)

[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$OutputEncoding = [System.Text.Encoding]::UTF8
$ErrorActionPreference = "Stop"

$repoRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot ".."))
Set-Location -LiteralPath $repoRoot
$utf8NoBom = New-Object System.Text.UTF8Encoding($false)

$AppName        = "<app_name>"
$VersionFileRel = "<version_file>"
$ChangelogRel   = "<changelog_file>"
$OutDir         = Join-Path $repoRoot "dist/vps"
$StrictVersion99Pattern = '^(?<maj>0|[1-9][0-9]?)\.(?<min>0|[1-9][0-9]?)\.(?<pat>0|[1-9][0-9]?)$'

function Parse-StrictSemVer {
    param([string]$Raw)
    $m = [regex]::Match("$Raw", $StrictVersion99Pattern)
    if (-not $m.Success) { throw "Version '$Raw' sai chuẩn 0..99 (không số 0 dẫn đầu)." }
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
    if ($pat -lt 99) { $pat++ } elseif ($min -lt 99) { $min++; $pat = 0 } elseif ($maj -lt 99) { $maj++; $min = 0; $pat = 0 }
    else { throw "Version đã chạm trần 99.99.99." }
    return Parse-StrictSemVer -Raw "$maj.$min.$pat"
}

function Assert-TwoSourceVersionGuard {
    param([PSCustomObject]$TargetSV, [string]$RemoteName, [switch]$AllowVersionJump)
    # Nguồn 1: change.md
    $lines = [System.IO.File]::ReadAllLines((Join-Path $repoRoot $ChangelogRel), [System.Text.Encoding]::UTF8)
    $headings = New-Object System.Collections.Generic.List[string]
    foreach ($l in $lines) {
        $m = [regex]::Match($l, '^## \[Version (?<ver>[^\]]+)\](?:\s*-\s*.*)?$')
        if ($m.Success) { $headings.Add($m.Groups["ver"].Value.Trim()) }
    }
    if (@($headings | Where-Object { $_ -ceq $TargetSV.String }).Count -ne 1 -or $headings[0] -cne $TargetSV.String) {
        throw "VERSION GUARD FAILED [Source 1 - $ChangelogRel]: mục '## [Version $($TargetSV.String)]' phải duy nhất và nằm trên cùng."
    }
    if ($headings.Count -gt 1) {
        $prevSV = Parse-StrictSemVer -Raw $headings[1]
        if ((Compare-StrictSemVer -A $TargetSV -B $prevSV) -le 0) { throw "VERSION GUARD FAILED [Source 1]: không lớn hơn '$($prevSV.String)'." }
        $next1 = Get-NextSequentialVersion -CurrentSV $prevSV
        if ($TargetSV.String -cne $next1.String) {
            if (-not $AllowVersionJump) { throw "VERSION JUMP BLOCKED [Source 1]: $($prevSV.String) -> $($TargetSV.String) (kế tiếp $($next1.String))." }
            Write-Host "[WARN] EXPLICIT VERSION JUMP AUTHORIZED (-AllowVersionJump) [Source 1]: $($prevSV.String) -> $($TargetSV.String)" -ForegroundColor Yellow
        }
    }
    # Nguồn 2: git ls-remote --tags
    $prevEap = $ErrorActionPreference; $ErrorActionPreference = "Continue"
    try { $raw = @(& git ls-remote --tags $RemoteName 2>&1); $code = $LASTEXITCODE } finally { $ErrorActionPreference = $prevEap }
    if ($code -ne 0) { throw "VERSION GUARD FAILED [Source 2]: git ls-remote --tags $RemoteName lỗi (exit $code)." }
    $tagRx = '^refs/tags/v(?<ver>(?:0|[1-9][0-9]?)\.(?:0|[1-9][0-9]?)\.(?:0|[1-9][0-9]?))$'
    $latest = $null
    foreach ($line in $raw) {
        $cols = "$line".Trim() -split '\s+'
        if ($cols.Count -lt 2 -or $cols[1].EndsWith('^{}')) { continue }
        $m = [regex]::Match($cols[1], $tagRx)
        if ($m.Success) {
            $sv = Parse-StrictSemVer -Raw $m.Groups["ver"].Value
            if ($null -eq $latest -or (Compare-StrictSemVer -A $sv -B $latest) -gt 0) { $latest = $sv }
        }
    }
    if ($null -ne $latest) {
        $cmp = Compare-StrictSemVer -A $TargetSV -B $latest
        if ($cmp -lt 0) { throw "VERSION GUARD FAILED [Source 2]: $($TargetSV.String) nhỏ hơn remote tag $($latest.String)." }
        if ($cmp -gt 0) {
            $next2 = Get-NextSequentialVersion -CurrentSV $latest
            if ($TargetSV.String -cne $next2.String) {
                if (-not $AllowVersionJump) { throw "VERSION JUMP BLOCKED [Source 2]: $($latest.String) -> $($TargetSV.String) (kế tiếp $($next2.String))." }
                Write-Host "[WARN] EXPLICIT VERSION JUMP AUTHORIZED (-AllowVersionJump) [Source 2]: $($latest.String) -> $($TargetSV.String)" -ForegroundColor Yellow
            }
        }
    }
}

function Assert-DockerIgnore {
    $diPath = Join-Path $repoRoot ".dockerignore"
    if (-not (Test-Path -LiteralPath $diPath -PathType Leaf)) { throw "Thiếu .dockerignore tại root repo." }
    $diText = [System.IO.File]::ReadAllText($diPath, [System.Text.Encoding]::UTF8)
    foreach ($req in @('(?m)^\.git/?\s*$', '(?m)^\.env(\*|\..+)?\s*$')) {
        if (-not [regex]::IsMatch($diText, $req)) { throw ".dockerignore thiếu quy tắc chặn bắt buộc khớp mẫu: $req" }
    }
}

function Compress-FileGZip {
    param([string]$SourcePath, [string]$DestPath)
    $inStream = [System.IO.File]::OpenRead($SourcePath)
    try {
        $outStream = [System.IO.File]::Create($DestPath)
        try {
            $gzStream = New-Object System.IO.Compression.GZipStream($outStream, [System.IO.Compression.CompressionLevel]::Optimal)
            try { $inStream.CopyTo($gzStream) } finally { $gzStream.Dispose() }
        } finally { $outStream.Dispose() }
    } finally { $inStream.Dispose() }
}

# 1. Khóa worktree sạch 100%
$dirty = @(& git status --porcelain)
if ($LASTEXITCODE -ne 0 -or $dirty.Count -gt 0) { throw "Từ chối build: git status chưa sạch ($($dirty.Count) dòng thay đổi)." }

# 2. Đọc version chuẩn 0..99 & xác minh HEAD == vX.Y.Z^{commit}
$verRaw = [System.IO.File]::ReadAllText((Join-Path $repoRoot $VersionFileRel), [System.Text.Encoding]::UTF8)
$vm = [regex]::Match($verRaw, '<version_read_regex>')
if (-not $vm.Success) { throw "Không đọc được version từ $VersionFileRel" }
$targetSV = Parse-StrictSemVer -Raw $vm.Groups["ver"].Value
$Version = $targetSV.String

$headSha = (& git rev-parse HEAD).Trim()
$tagCommit = (& git rev-parse "v${Version}^{commit}" 2>$null).Trim()
if ($LASTEXITCODE -ne 0 -or $tagCommit -ne $headSha) {
    throw "KHÓA TAG-HEAD THẤT BẠI: local tag 'v$Version' không tồn tại hoặc không trỏ đúng HEAD ($headSha)."
}

# 3. Cổng 2 nguồn & .dockerignore
Assert-TwoSourceVersionGuard -TargetSV $targetSV -RemoteName $Remote -AllowVersionJump:$AllowVersionJump
Assert-DockerIgnore

if (-not $SkipTests) {
    Write-Host ">>> [1/3] Chạy bộ test (<test_command>)..." -ForegroundColor Cyan
    <test_command>
    if ($LASTEXITCODE -ne 0) { throw "Bộ test thất bại trước khi build Docker." }
}

# 4. Build Docker image cho linux/<arch>
$imageTag = "${AppName}:${Version}"
Write-Host ">>> [2/3] docker buildx build ($imageTag, linux/$Arch)..." -ForegroundColor Cyan
& docker buildx build --platform "linux/$Arch" --build-arg "APP_VERSION=$Version" --label "org.opencontainers.image.version=$Version" -t $imageTag --load .
if ($LASTEXITCODE -ne 0) { throw "docker buildx build thất bại." }

# 5. Đóng gói nhị phân an toàn .docker.tar.gz + checksums.txt
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$tarGzName = "${AppName}-${Version}-linux-${Arch}.docker.tar.gz"
$tarGzPath = Join-Path $OutDir $tarGzName
$rawTar    = Join-Path $OutDir "${AppName}-${Version}-linux-${Arch}.docker.tar"
$csPath    = Join-Path $OutDir "checksums.txt"

Write-Host ">>> [3/3] Xuất $tarGzName bằng docker save -o + GZipStream..." -ForegroundColor Cyan
try {
    & docker save -o $rawTar $imageTag
    if ($LASTEXITCODE -ne 0) { throw "docker save thất bại." }
    Compress-FileGZip -SourcePath $rawTar -DestPath $tarGzPath
} finally {
    if (Test-Path -LiteralPath $rawTar) { Remove-Item -LiteralPath $rawTar -Force -ErrorAction SilentlyContinue }
}

$hash = (Get-FileHash -LiteralPath $tarGzPath -Algorithm SHA256).Hash.ToLowerInvariant()
[System.IO.File]::WriteAllText($csPath, "$hash  $tarGzName`n", $utf8NoBom)
Write-Host ">>> Build thành công: $tarGzPath (SHA-256: $hash)" -ForegroundColor Green
```
