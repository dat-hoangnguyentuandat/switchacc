# switchacc

Lightweight desktop utility for managing and switching Antigravity and Codex accounts on Windows, packaged as a single executable with an embedded WebView2 UI, Codex broker, and MCP server.

## Stack

- **Backend:** Go 1.24+ (`cmd/switcher`, `internal/engines/{antigravity,codex}`, `updater`)
- **Frontend:** React + TypeScript + Vite (`frontend/`, embedded via `go:embed` in `ui/webui/dist`)
- **Runtime:** Native Windows Edge WebView2 (`go-webview2`)

## Build from Source

### Prerequisites

- Go 1.24+
- Node.js 20+
- Microsoft Edge WebView2 Runtime (Windows 10/11)

### Build

```powershell
# 1. Build embedded frontend
cd frontend
npm ci
npm run build
cd ..

# 2. Build single-binary switchacc.exe
$ldflags = @(
  "-H windowsgui -s -w"
  "-X 'switchacc/internal/core/version.Version=1.5.25'"
  "-X 'switchacc/internal/core/version.GitCommit=$(git rev-parse --short HEAD)'"
  "-X 'switchacc/internal/engines/antigravity/connector.DefaultOAuthClientSecret=$env:SWITCHACC_OAUTH_CLIENT_SECRET'"
  "-X 'switchacc/internal/engines/antigravity/connector.DefaultUnifiedOAuthClientSecret=$env:SWITCHACC_UNIFIED_OAUTH_CLIENT_SECRET'"
) -join " "

go build -ldflags $ldflags -o switchacc.exe ./cmd/switcher
```

## Runtime Data

All runtime state (account stores, quota caches, logs, preferences, WebView2 profile) is stored outside the source tree:

- **Windows:** `%APPDATA%\switchacc\`
- **Override:** `SWITCHACC_DATA_DIR`

## Releases & Auto-Update

Pushing a version tag (`v*.*.*`) triggers `.github/workflows/release.yml`, which builds `switchacc-windows-amd64.exe` and `checksums.txt` and publishes them directly to GitHub Releases. The app checks GitHub Releases automatically and supports in-app SHA-256 verified updates.

## License

See [LICENSE](LICENSE).
