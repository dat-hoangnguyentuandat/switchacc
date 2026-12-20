param(
    [Parameter(Mandatory)]
    [ValidatePattern('^v[0-9]+\.[0-9]+\.[0-9]+$')]
    [string]$Tag,
    [switch]$Prune,
    [string]$BuildDir = '.'
)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$version = [semver]$Tag.Substring(1)
$releases = gh release list --limit 100 --exclude-drafts --exclude-pre-releases --json tagName | ConvertFrom-Json
$older = foreach ($release in $releases) {
    $name = $release.tagName
    if ($name -cnotmatch '^v[0-9]+\.[0-9]+\.[0-9]+$') { continue }
    $other = [semver]$name.Substring(1)
    if ($other -gt $version) { throw "A newer release already exists ($name)" }
    if ($other -lt $version) { $name }
}
if (-not $Prune) { return }

$latest = gh api 'repos/{owner}/{repo}/releases/latest' | ConvertFrom-Json
if ($latest.tag_name -cne $Tag) { throw "$Tag is not the latest release" }
foreach ($file in 'switchacc-windows-amd64.exe', 'checksums.txt') {
    $asset = $latest.assets | Where-Object name -CEQ $file
    $hash = (Get-FileHash (Join-Path $BuildDir $file) -Algorithm SHA256).Hash
    if ($asset.state -ne 'uploaded' -or $asset.digest -ne "sha256:$hash") {
        throw "Could not verify $file on GitHub"
    }
}

# Keep Git tags so the source history remains accessible.
foreach ($name in $older) {
    Write-Host "Removing superseded release $name"
    gh release delete $name --yes
}
