<div align="center">

<img src="assets/logo.png" alt="switchacc" width="96" />

# switchacc

A lightweight Windows desktop utility for managing and switching Antigravity and Codex accounts, packaged as a single executable with an embedded WebView2 UI, Codex broker, and MCP server.

[Download Latest Release](https://github.com/dat-hoangnguyentuandat/switchacc/releases/latest) · [Releases](https://github.com/dat-hoangnguyentuandat/switchacc/releases) · [Report an Issue](https://github.com/dat-hoangnguyentuandat/switchacc/issues)

![Release](https://img.shields.io/github/v/release/dat-hoangnguyentuandat/switchacc?style=flat-square&color=1f6feb)
![License](https://img.shields.io/badge/license-MIT-2ea043?style=flat-square)
![Platform](https://img.shields.io/badge/platform-Windows%20x64-4c566a?style=flat-square)
![Go](https://img.shields.io/badge/go-1.26+-00add8?style=flat-square)

<br />

<img src="assets/preview.png" alt="switchacc preview" width="100%" />

</div>

---

## Build from Source

**Prerequisites:** Go 1.26+, Node.js 22+, Windows 10/11 (Edge WebView2 Runtime).

```powershell
# 1. Build embedded frontend
cd frontend
npm ci
npm run build
cd ..

# 2. Build single-binary switchacc.exe
$ldflags = @(
  "-H windowsgui -s -w"
  "-X 'switchacc/internal/core/version.Version=1.5.28'"
  "-X 'switchacc/internal/core/version.GitCommit=$(git rev-parse --short HEAD)'"
  "-X 'switchacc/internal/engines/antigravity/connector.DefaultOAuthClientSecret=$env:SWITCHACC_OAUTH_CLIENT_SECRET'"
  "-X 'switchacc/internal/engines/antigravity/connector.DefaultUnifiedOAuthClientSecret=$env:SWITCHACC_UNIFIED_OAUTH_CLIENT_SECRET'"
) -join " "

go build -ldflags $ldflags -o switchacc.exe ./cmd/switcher
```

## Runtime Data

All runtime state (account stores, quota caches, logs, preferences, WebView2 profile) is stored in `%APPDATA%\switchacc\` (override with `SWITCHACC_DATA_DIR`).

## Releases & Auto-Update

Pushing a version tag (`v*.*.*`) triggers `.github/workflows/release.yml` to build and publish `switchacc-windows-amd64.exe` and `checksums.txt` directly to GitHub Releases. The app checks for new releases and verifies SHA-256 before applying updates in-app.

## License

MIT - see [LICENSE](LICENSE).
