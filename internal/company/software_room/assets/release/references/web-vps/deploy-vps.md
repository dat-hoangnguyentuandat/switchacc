# Script Mẫu (`web-vps`): `scripts/deploy_vps.ps1`

Dùng mẫu này khi **Owner yêu cầu** tạo hoặc chuẩn hóa `scripts/deploy_vps.ps1` cho nhánh **`web-vps`**. Script chạy trên PC Windows bằng PowerShell, thực thi Cổng 2 nguồn, kiểm SHA-256 local, hỗ trợ `-DryRun`, SCP gói `.docker.tar.gz` lên VPS, chạy block **POSIX `sh -eu` đã chuẩn hóa LF (`\r\n → \n`)** qua SSH: kiểm `sha256sum -c` fail-closed, `docker load`, backup DB trước migration, ghi atomic `.env.release` (**cấm chạm `.env.prod`**), `up -d --no-build --no-deps` bảo toàn `cloudflared`/`db`, active healthcheck `/health` + version live, **auto-rollback** nếu lỗi, và dọn staging + giữ `2–3` image gần nhất.

## Placeholder cần thay theo repo

| Placeholder | Ý nghĩa |
| :--- | :--- |
| `<app_name>` | Tên ứng dụng / Docker image |
| `<version_file>` | Đường dẫn file version nguồn |
| `<version_read_regex>` | Regex đọc chuỗi version `(?<ver>[^"]+)` |
| `<changelog_file>` | Đường dẫn changelog (mặc định `change.md`) |
| `<health_check_cmd>` | Lệnh kiểm health & version bên trong VPS (vd `curl -fsS http://127.0.0.1:8080/health` hoặc `docker compose exec -T web wget -qO- http://127.0.0.1:8080/health`) |
| `<db_backup_cmd>` | Lệnh backup DB tùy chọn trước khi chạy migration (để rỗng nếu web không có DB/migration) |

## Mã script mẫu (`scripts/deploy_vps.ps1`)

```powershell
# scripts/deploy_vps.ps1 (nhánh web-vps)
param(
    [Parameter(Mandatory = $true)][string]$VpsHost,
    [string]$VpsUser = "deploy",
    [int]$SshPort = 22,
    [string]$RemoteDir = "/opt/<app_name>",
    [string]$WebService = "web",
    [ValidateSet("amd64", "arm64")][string]$Arch = "amd64",
    [string]$Remote = "origin",
    [switch]$AllowVersionJump,
    [switch]$DryRun,
    [switch]$SkipDbBackup,
    [ValidateRange(2, 10)][int]$KeepImages = 3
)

[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$OutputEncoding = [System.Text.Encoding]::UTF8
$ErrorActionPreference = "Stop"

$repoRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot ".."))
Set-Location -LiteralPath $repoRoot

$AppName        = "<app_name>"
$VersionFileRel = "<version_file>"
$ChangelogRel   = "<changelog_file>"
$DistDir        = Join-Path $repoRoot "dist/vps"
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

# 1. Đọc version & chạy Cổng 2 nguồn
$verRaw = [System.IO.File]::ReadAllText((Join-Path $repoRoot $VersionFileRel), [System.Text.Encoding]::UTF8)
$vm = [regex]::Match($verRaw, '<version_read_regex>')
if (-not $vm.Success) { throw "Không đọc được version từ $VersionFileRel" }
$targetSV = Parse-StrictSemVer -Raw $vm.Groups["ver"].Value
$Version = $targetSV.String
Assert-TwoSourceVersionGuard -TargetSV $targetSV -RemoteName $Remote -AllowVersionJump:$AllowVersionJump

# 2. Xác minh artifact & SHA-256 cục bộ
$tarGzName = "${AppName}-${Version}-linux-${Arch}.docker.tar.gz"
$tarGzPath = Join-Path $DistDir $tarGzName
$csPath    = Join-Path $DistDir "checksums.txt"
if (-not (Test-Path -LiteralPath $tarGzPath) -or -not (Test-Path -LiteralPath $csPath)) {
    throw "Thiếu $tarGzPath hoặc $csPath. Chạy scripts/build_docker_vps.ps1 trước."
}
$csText = [System.IO.File]::ReadAllText($csPath, [System.Text.Encoding]::UTF8).Trim()
$csMatch = [regex]::Match($csText, "^(?<hash>[0-9a-f]{64})  $([regex]::Escape($tarGzName))$")
if (-not $csMatch.Success) { throw "checksums.txt sai định dạng hoặc không khớp $tarGzName." }
$actualHash = (Get-FileHash -LiteralPath $tarGzPath -Algorithm SHA256).Hash.ToLowerInvariant()
if ($actualHash -ne $csMatch.Groups["hash"].Value) { throw "LỆCH SHA-256 local cho $tarGzName." }

# 3. Kiểm tra SSH & tiền điều kiện VPS (cấm chạm .env.prod)
$sshTarget = "${VpsUser}@${VpsHost}"
$precheck = 'set -eu; test -f "$1/.env.prod"; test -f "$1/docker-compose.prod.yml"; mkdir -p "$1/staging" "$1/backups"; echo OK'
$preOut = ($precheck -replace "`r`n", "`n") | & ssh -p $SshPort -o BatchMode=yes -o ConnectTimeout=10 $sshTarget sh -s -- $RemoteDir
if ($LASTEXITCODE -ne 0 -or ("$preOut".Trim() -notmatch 'OK$')) {
    throw "Kiểm tra tiền điều kiện VPS thất bại (SSH / thiếu $RemoteDir/.env.prod hoặc docker-compose.prod.yml)."
}

if ($DryRun) {
    Write-Host ">>> [DRY-RUN PASS] Version=$Version | Artifact=$tarGzName | SHA-256=$actualHash | Target=$sshTarget:$RemoteDir | Service=$WebService | KeepImages=$KeepImages" -ForegroundColor Green
    exit 0
}

# 4. SCP gói tar.gz + checksums.txt sang staging/
Write-Host ">>> [1/2] SCP $tarGzName + checksums.txt -> ${sshTarget}:${RemoteDir}/staging/..." -ForegroundColor Cyan
& scp -P $SshPort $tarGzPath $csPath "${sshTarget}:${RemoteDir}/staging/"
if ($LASTEXITCODE -ne 0) { throw "scp thất bại." }

# 5. Block POSIX sh thực thi deploy + healthcheck + auto-rollback (chuẩn hóa LF bắt buộc)
$skipBackupFlag = if ($SkipDbBackup) { "1" } else { "0" }
$remoteScript = @'
set -eu
REMOTE_DIR="$1"
APP_NAME="$2"
NEW_VER="$3"
TAR_FILE="$4"
WEB_SVC="$5"
SKIP_BACKUP="$6"
KEEP_IMAGES="$7"

PREV_VER=""
if [ -f "$REMOTE_DIR/.env.release" ]; then
    PREV_VER="$(awk -F= '/^APP_VERSION=/{print $2}' "$REMOTE_DIR/.env.release" | tr -d '\r\n')"
fi

cd "$REMOTE_DIR/staging"
sha256sum -c checksums.txt
docker load -i "$TAR_FILE"
docker image inspect "${APP_NAME}:${NEW_VER}" >/dev/null

if [ "$SKIP_BACKUP" != "1" ]; then
    TS="$(date +%Y%m%d_%H%M%S)"
    # Hook backup DB tùy repo (ví dụ pg_dump > "$REMOTE_DIR/backups/db_${TS}.sql.gz")
    : "${TS}"
fi

cd "$REMOTE_DIR"
printf 'APP_VERSION=%s\n' "$NEW_VER" > .env.release.tmp
mv .env.release.tmp .env.release

docker compose --env-file .env.prod --env-file .env.release -f docker-compose.prod.yml up -d --no-build --no-deps "$WEB_SVC"

HEALTH_OK=0
for i in 1 2 3 4 5 6 7 8 9 10 11 12; do
    if BODY="$(<health_check_cmd> 2>/dev/null)" && printf '%s' "$BODY" | grep -q "$NEW_VER"; then
        HEALTH_OK=1
        break
    fi
    sleep 3
done

if [ "$HEALTH_OK" -ne 1 ]; then
    echo "HEALTHCHECK FAILED for ${APP_NAME}:${NEW_VER}" >&2
    if [ -n "$PREV_VER" ] && [ "$PREV_VER" != "$NEW_VER" ]; then
        echo "AUTO-ROLLBACK to ${PREV_VER}..." >&2
        printf 'APP_VERSION=%s\n' "$PREV_VER" > .env.release.tmp
        mv .env.release.tmp .env.release
        docker compose --env-file .env.prod --env-file .env.release -f docker-compose.prod.yml up -d --no-build --no-deps "$WEB_SVC"
        sleep 3
        <health_check_cmd> >/dev/null 2>&1 || true
    fi
    exit 1
fi

rm -f "$REMOTE_DIR/staging/$TAR_FILE" "$REMOTE_DIR/staging/checksums.txt"

COUNT=0
for TAG in $(docker images --format '{{.Tag}}' "$APP_NAME" | grep -E '^[0-9]+\.[0-9]+\.[0-9]+$'); do
    if [ "$TAG" = "$NEW_VER" ] || [ "$TAG" = "$PREV_VER" ]; then continue; fi
    COUNT=$((COUNT + 1))
    if [ "$COUNT" -gt "$KEEP_IMAGES" ]; then
        docker rmi "${APP_NAME}:${TAG}" >/dev/null 2>&1 || true
    fi
done
echo "DEPLOY_PASS:${NEW_VER}"
'@
$remoteScript = $remoteScript -replace "\r\n", "\n"

Write-Host ">>> [2/2] Thực thi deploy & healthcheck trên VPS..." -ForegroundColor Cyan
$deployOut = $remoteScript | & ssh -p $SshPort -o BatchMode=yes $sshTarget sh -s -- $RemoteDir $AppName $Version $tarGzName $WebService $skipBackupFlag $KeepImages
if ($LASTEXITCODE -ne 0 -or ("$deployOut" -notmatch "DEPLOY_PASS:$([regex]::Escape($Version))")) {
    throw "Deploy lên VPS thất bại (đã kích hoạt auto-rollback nếu có bản cũ). Output: $deployOut"
}
Write-Host ">>> DEPLOY VPS PASS: ${AppName}:${Version}. Tiếp tục Bước 5: push branch & tag v$Version lên GitHub Private." -ForegroundColor Green
```
