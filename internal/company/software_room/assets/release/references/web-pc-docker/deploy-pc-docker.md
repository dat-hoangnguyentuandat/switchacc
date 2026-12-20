# Script Mẫu (`web-pc-docker`): `scripts/deploy_pc_docker.ps1`

Dùng mẫu này khi **Owner yêu cầu** tạo hoặc chuẩn hóa `scripts/deploy_pc_docker.ps1` cho nhánh **`web-pc-docker`**. Script chạy trực tiếp trên PC Windows làm Docker host với các khóa an toàn bắt buộc: **cấm `$RuntimeDir` trùng hoặc nằm trong repo Git**, **cấm chạm `.env.prod`**, truyền **đường dẫn đầy đủ** cho `--env-file` và `-f` (vì Docker Compose CLI phân giải `--env-file` theo CWD), cập nhật atomic `.env.release`, `up -d --no-build --no-deps` bảo toàn `cloudflared`/`db`, healthcheck cục bộ + live domain, **auto-rollback ~3s**, dọn image cũ giữ `2–3` bản, và nhắc backup ngoài Git.

## Placeholder cần thay theo repo

| Placeholder | Ý nghĩa |
| :--- | :--- |
| `<app_name>` | Tên ứng dụng / Docker image cục bộ |
| `<version_file>` | Đường dẫn file version nguồn |
| `<version_read_regex>` | Regex đọc chuỗi version `(?<ver>[^"]+)` |
| `<changelog_file>` | Đường dẫn file changelog (mặc định `change.md`) |

## Mã script mẫu (`scripts/deploy_pc_docker.ps1`)

```powershell
# scripts/deploy_pc_docker.ps1 (nhánh web-pc-docker)
param(
    [Parameter(Mandatory = $true)][string]$RuntimeDir,
    [string]$WebService = "web",
    [string]$HealthUrl = "http://127.0.0.1:8080/health",
    [string]$LiveDomainUrl = "",
    [string]$Remote = "origin",
    [switch]$AllowVersionJump,
    [switch]$DryRun,
    [ValidateRange(2, 10)][int]$KeepImages = 3
)

[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$OutputEncoding = [System.Text.Encoding]::UTF8
$ErrorActionPreference = "Stop"

$repoRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot ".."))
$utf8NoBom = New-Object System.Text.UTF8Encoding($false)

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
        throw "VERSION GUARD FAILED [Source 1 - $ChangelogRel]: thiếu hoặc sai vị trí '## [Version $($TargetSV.String)]'."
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
    try { $raw = @(& git -C $repoRoot ls-remote --tags $RemoteName 2>&1); $code = $LASTEXITCODE } finally { $ErrorActionPreference = $prevEap }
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

function Write-EnvReleaseAtomic {
    param([string]$Dir, [string]$Ver)
    $tmpPath = Join-Path $Dir ".env.release.tmp"
    $relPath = Join-Path $Dir ".env.release"
    [System.IO.File]::WriteAllText($tmpPath, "APP_VERSION=$Ver`n", $utf8NoBom)
    Move-Item -LiteralPath $tmpPath -Destination $relPath -Force
}

function Test-HealthEndpoint {
    param([string]$Url, [string]$ExpectedVer, [int]$Attempts = 10)
    for ($i = 1; $i -le $Attempts; $i++) {
        try {
            $resp = Invoke-WebRequest -UseBasicParsing -Uri $Url -TimeoutSec 4
            if ($resp.StatusCode -eq 200 -and ($ExpectedVer -eq "" -or $resp.Content.Contains($ExpectedVer))) { return $true }
        } catch { Start-Sleep -Seconds 2 }
    }
    return $false
}

# 1. Khóa an toàn: CẤM $RuntimeDir trùng hoặc nằm trong $repoRoot
$resolvedRuntime = [System.IO.Path]::GetFullPath($RuntimeDir).TrimEnd('\', '/')
$resolvedRepo    = $repoRoot.TrimEnd('\', '/')
if ($resolvedRuntime.Equals($resolvedRepo, [System.StringComparison]::OrdinalIgnoreCase) -or
    $resolvedRuntime.StartsWith("$resolvedRepo\", [System.StringComparison]::OrdinalIgnoreCase)) {
    throw "KHÓA BẢO MẬT: RuntimeDir ($resolvedRuntime) KHÔNG được trùng hoặc nằm bên trong thư mục repo Git ($resolvedRepo)."
}

$envProdPath     = Join-Path $resolvedRuntime ".env.prod"
$envReleasePath  = Join-Path $resolvedRuntime ".env.release"
$composeFilePath = Join-Path $resolvedRuntime "docker-compose.prod.yml"
if (-not (Test-Path -LiteralPath $envProdPath -PathType Leaf) -or -not (Test-Path -LiteralPath $composeFilePath -PathType Leaf)) {
    throw "Thiếu $envProdPath hoặc $composeFilePath (cấm script tự tạo/ghi đè .env.prod)."
}

# 2. Đọc version, kiểm Cổng 2 nguồn & xác nhận local image tồn tại
$verRaw = [System.IO.File]::ReadAllText((Join-Path $repoRoot $VersionFileRel), [System.Text.Encoding]::UTF8)
$vm = [regex]::Match($verRaw, '<version_read_regex>')
if (-not $vm.Success) { throw "Không đọc được version từ $VersionFileRel" }
$targetSV = Parse-StrictSemVer -Raw $vm.Groups["ver"].Value
$Version = $targetSV.String
Assert-TwoSourceVersionGuard -TargetSV $targetSV -RemoteName $Remote -AllowVersionJump:$AllowVersionJump

$imageTag = "${AppName}:${Version}"
& docker image inspect $imageTag 2>$null | Out-Null
if ($LASTEXITCODE -ne 0) { throw "Chưa có local image '$imageTag'. Chạy scripts/build_docker_pc.ps1 trước." }

$prevVer = ""
if (Test-Path -LiteralPath $envReleasePath -PathType Leaf) {
    $pm = [regex]::Match([System.IO.File]::ReadAllText($envReleasePath, [System.Text.Encoding]::UTF8), '(?m)^APP_VERSION=(?<v>\S+)')
    if ($pm.Success) { $prevVer = $pm.Groups["v"].Value.Trim() }
}

if ($DryRun) {
    Write-Host ">>> [DRY-RUN PASS] Image=$imageTag | Prev=$prevVer | RuntimeDir=$resolvedRuntime | Service=$WebService | KeepImages=$KeepImages" -ForegroundColor Green
    exit 0
}

# 3. Deploy atomic + bảo toàn cloudflared/db (truyền đầy đủ đường dẫn cho --env-file và -f)
Write-Host ">>> [1/3] Ghi atomic .env.release ($prevVer -> $Version) & khởi chạy $WebService..." -ForegroundColor Cyan
Write-EnvReleaseAtomic -Dir $resolvedRuntime -Ver $Version
& docker compose --project-directory $resolvedRuntime --env-file $envProdPath --env-file $envReleasePath -f $composeFilePath up -d --no-build --no-deps $WebService
if ($LASTEXITCODE -ne 0) { throw "docker compose up thất bại." }

# 4. Healthcheck cục bộ + live domain; auto-rollback ~3s nếu lỗi
Write-Host ">>> [2/3] Kiểm tra health ($HealthUrl)..." -ForegroundColor Cyan
$ok = Test-HealthEndpoint -Url $HealthUrl -ExpectedVer $Version -Attempts 10
if ($ok -and -not [string]::IsNullOrWhiteSpace($LiveDomainUrl)) {
    $ok = Test-HealthEndpoint -Url $LiveDomainUrl -ExpectedVer $Version -Attempts 6
}
if (-not $ok) {
    Write-Host "HEALTHCHECK THẤT BẠI cho $imageTag — đang auto-rollback..." -ForegroundColor Red
    if (-not [string]::IsNullOrWhiteSpace($prevVer) -and $prevVer -ne $Version) {
        Write-EnvReleaseAtomic -Dir $resolvedRuntime -Ver $prevVer
        & docker compose --project-directory $resolvedRuntime --env-file $envProdPath --env-file $envReleasePath -f $composeFilePath up -d --no-build --no-deps $WebService
        $null = Test-HealthEndpoint -Url $HealthUrl -ExpectedVer $prevVer -Attempts 6
    }
    throw "Deploy PC Docker thất bại (đã rollback về '$prevVer' nếu có)."
}

# 5. Dọn image cũ (bảo vệ $Version và $prevVer)
Write-Host ">>> [3/3] Dọn image cũ (giữ $KeepImages bản, bảo vệ $Version và $prevVer)..." -ForegroundColor Cyan
$tags = @(& docker images --format '{{.Tag}}' $AppName | Where-Object { $_ -match '^\d+\.\d+\.\d+$' })
$kept = 0
foreach ($t in $tags) {
    if ($t -eq $Version -or $t -eq $prevVer) { continue }
    $kept++
    if ($kept -gt $KeepImages) { & docker rmi "${AppName}:${t}" 2>$null | Out-Null }
}

Write-Host ">>> DEPLOY PC DOCKER PASS: $imageTag. Nhắc nhở: duy trì backup định kỳ DB/uploads/.env.prod ra ổ đĩa hoặc cloud ngoài Git." -ForegroundColor Green
Write-Host ">>> Tiếp tục Bước 5: push branch & tag v$Version lên GitHub Private." -ForegroundColor Green
```
