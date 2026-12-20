$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path (Join-Path $PSScriptRoot '../..')).Path
$work = Join-Path ([IO.Path]::GetTempPath()) ('switchacc-e2e-' + [guid]::NewGuid())
$src = Join-Path $work 'src'
New-Item -ItemType Directory -Path $src | Out-Null
Write-Host "QA workspace $work"
Push-Location $repo
try {
    Copy-Item internal,updater,go.mod,go.sum -Destination $src -Recurse
    New-Item -ItemType Directory -Path "$src/ui/webui" | Out-Null
    Copy-Item ui/webui/*.go -Destination "$src/ui/webui"
    Copy-Item "$PSScriptRoot/*.cjs" -Destination $work
    npm.cmd install --prefix $work --no-audit --no-fund --ignore-scripts playwright-core@1.66.1
    if ($LASTEXITCODE) { throw 'Playwright install failed' }
    npm.cmd --prefix frontend run build -- --outDir "$src/ui/webui/dist"
    if ($LASTEXITCODE) { throw 'Frontend build failed' }
    node "$work/build.cjs"
    if ($LASTEXITCODE) { throw 'Offline build failed' }
    node "$work/wv.cjs"
    $native = $LASTEXITCODE
    node "$work/check.cjs"
    $browser = $LASTEXITCODE
    node "$work/check.cjs" --boundaries
    $boundaries = $LASTEXITCODE
    Set-Location $src
    go test ./ui/webui -run '^TestOfflineRelease' -count=1 -v
    $release = $LASTEXITCODE
    Write-Host "Exit codes WebView2=$native Edge=$browser Boundary=$boundaries Release=$release"
    if ($native -or $browser -or $boundaries -or $release) { exit 1 }
} finally {
    Pop-Location
}
