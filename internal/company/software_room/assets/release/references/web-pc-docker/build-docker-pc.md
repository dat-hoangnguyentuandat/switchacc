# Script Mẫu (`web-pc-docker`): `scripts/build_docker_pc.ps1`

Dùng mẫu này khi **Owner yêu cầu** tạo hoặc chuẩn hóa `scripts/build_docker_pc.ps1` cho nhánh **`web-pc-docker`**. Script khóa sạch worktree, kiểm `HEAD == vX.Y.Z^{commit}`, tái kiểm Cổng 2 nguồn, kiểm `.dockerignore`, build trực tiếp local Docker image `<app_name>:<Version>` (không nén tar), và chạy **ephemeral smoke test container** cô lập trên `127.0.0.1:<SmokeTestPort>` (dọn container trong khối `finally`).

## Placeholder cần thay theo repo

| Placeholder | Ý nghĩa |
| :--- | :--- |
| `<app_name>` | Tên ứng dụng / Docker image cục bộ |
| `<version_file>` | Đường dẫn file version nguồn |
| `<version_read_regex>` | Regex đọc chuỗi version `(?<ver>[^"]+)` |
| `<changelog_file>` | Đường dẫn file changelog (mặc định `change.md`) |
| `<internal_port>` | Cổng lắng nghe bên trong container web (ví dụ `8080`, `3000`) |
| `<test_command>` | Lệnh chạy kiểm thử trước khi build Docker image |

## Mã script mẫu (`scripts/build_docker_pc.ps1`)

```powershell
# scripts/build_docker_pc.ps1 (nhánh web-pc-docker)
param(
    [string]$Remote = "origin",
    [switch]$AllowVersionJump,
    [switch]$SkipTests,
    [int]$SmokeTestPort = 18080,
    [int]$InternalPort = 8080,
    [string]$HealthPath = "/health"
)

[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$OutputEncoding = [System.Text.Encoding]::UTF8
$ErrorActionPreference = "Stop"

$repoRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot ".."))
Set-Location -LiteralPath $repoRoot

$AppName        = "<app_name>"
$VersionFileRel = "<version_file>"
$ChangelogRel   = "<changelog_file>"
$StrictVersion99Pattern = '^(?<maj>0|[1-9][0-9]?)\.(?<min>0|[1-9][0-9]?)\.(?<pat>0|[1-9][0-9]?)$'

function Parse-StrictSemVer {
    param([string]$Raw)
    $m = [regex]::Match("$Raw", $StrictVersion99Pattern)
    if (-not $m.Success) { throw "Version '$Raw' sai chuẩn 0..99." }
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
    else { throw "Version chạm trần 99.99.99." }
    return Parse-StrictSemVer -Raw "$maj.$min.$pat"
}

function Assert-TwoSourceVersionGuard {
    param([PSCustomObject]$TargetSV, [string]$RemoteName, [switch]$AllowVersionJump)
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
            if (-not $AllowVersionJump) { throw "VERSION JUMP BLOCKED [Source 1]: $($prevSV.String) -> $($TargetSV.String)." }
            Write-Host "[WARN] EXPLICIT VERSION JUMP AUTHORIZED (-AllowVersionJump) [Source 1]: $($prevSV.String) -> $($TargetSV.String)" -ForegroundColor Yellow
        }
    }
    $prevEap = $ErrorActionPreference; $ErrorActionPreference = "Continue"
    try { $raw = @(& git ls-remote --tags $RemoteName 2>&1); $code = $LASTEXITCODE } finally { $ErrorActionPreference = $prevEap }
    if ($code -ne 0) { throw "VERSION GUARD FAILED [Source 2]: git ls-remote --tags $RemoteName lỗi." }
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
        if ($cmp -lt 0) { throw "VERSION GUARD FAILED [Source 2]: $($TargetSV.String) < remote $($latest.String)." }
        if ($cmp -gt 0) {
            $next2 = Get-NextSequentialVersion -CurrentSV $latest
            if ($TargetSV.String -cne $next2.String) {
                if (-not $AllowVersionJump) { throw "VERSION JUMP BLOCKED [Source 2]: $($latest.String) -> $($TargetSV.String)." }
                Write-Host "[WARN] EXPLICIT VERSION JUMP AUTHORIZED (-AllowVersionJump) [Source 2]: $($latest.String) -> $($TargetSV.String)" -ForegroundColor Yellow
            }
        }
    }
}

# 1. Khóa worktree sạch 100% & HEAD == vX.Y.Z^{commit}
$dirty = @(& git status --porcelain)
if ($LASTEXITCODE -ne 0 -or $dirty.Count -gt 0) { throw "Từ chối build: git status chưa sạch ($($dirty.Count) dòng)." }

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

# 2. Cổng 2 nguồn & .dockerignore
Assert-TwoSourceVersionGuard -TargetSV $targetSV -RemoteName $Remote -AllowVersionJump:$AllowVersionJump
$diPath = Join-Path $repoRoot ".dockerignore"
if (-not (Test-Path -LiteralPath $diPath -PathType Leaf)) { throw "Thiếu .dockerignore tại root repo." }
$diText = [System.IO.File]::ReadAllText($diPath, [System.Text.Encoding]::UTF8)
foreach ($req in @('(?m)^\.git/?\s*$', '(?m)^\.env(\*|\..+)?\s*$')) {
    if (-not [regex]::IsMatch($diText, $req)) { throw ".dockerignore thiếu quy tắc chặn bắt buộc: $req" }
}

if (-not $SkipTests) {
    Write-Host ">>> [1/3] Chạy bộ test (<test_command>)..." -ForegroundColor Cyan
    <test_command>
    if ($LASTEXITCODE -ne 0) { throw "Bộ test thất bại trước khi build Docker." }
}

# 3. Build local Docker image
$imageTag = "${AppName}:${Version}"
Write-Host ">>> [2/3] docker build ($imageTag)..." -ForegroundColor Cyan
& docker build --build-arg "APP_VERSION=$Version" --label "org.opencontainers.image.version=$Version" -t $imageTag .
if ($LASTEXITCODE -ne 0) { throw "docker build thất bại." }

# 4. Ephemeral smoke test cô lập trên 127.0.0.1 (luôn dọn trong finally)
$smokeName = "${AppName}-smoke-$Version"
Write-Host ">>> [3/3] Smoke test cô lập tại http://127.0.0.1:${SmokeTestPort}${HealthPath}..." -ForegroundColor Cyan
try {
    & docker run -d --rm --name $smokeName -e "APP_VERSION=$Version" -p "127.0.0.1:${SmokeTestPort}:${InternalPort}" $imageTag | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "Không khởi chạy được smoke container." }

    $ok = $false
    for ($i = 1; $i -le 10; $i++) {
        try {
            $resp = Invoke-WebRequest -UseBasicParsing -Uri "http://127.0.0.1:${SmokeTestPort}${HealthPath}" -TimeoutSec 3
            if ($resp.StatusCode -eq 200) { $ok = $true; break }
        } catch { Start-Sleep -Seconds 2 }
    }
    if (-not $ok) { throw "Smoke test /health thất bại cho image $imageTag." }
} finally {
    & docker rm -f $smokeName 2>$null | Out-Null
}
Write-Host ">>> BUILD & SMOKE TEST PASS: $imageTag" -ForegroundColor Green
```
