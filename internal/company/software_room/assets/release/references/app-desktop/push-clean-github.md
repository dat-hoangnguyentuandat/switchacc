# Script Mẫu: `scripts/push_clean_github.ps1`

Dùng mẫu này khi **Owner yêu cầu** tạo mới hoặc chuẩn hóa `scripts/push_clean_github.ps1` cho repository cần đẩy source sạch lên GitHub mà loại bỏ các thư mục nội bộ (`docs/`, `reports/`, `plans/`, ...), đồng thời bảo toàn 100% lịch sử commit và thư mục nội bộ ở máy local. Cần thay thế toàn bộ các placeholder `<...>` cho phù hợp với repo.

## Bảng thông số cần tùy chỉnh theo repo

| Placeholder | Ý nghĩa |
| :--- | :--- |
| `<app_name>` | Tên ứng dụng hoặc tên sản phẩm |
| `<remote_name>` | Tên Git remote (ví dụ `origin`) |
| `<target_branch>` | Nhánh đích trên remote (ví dụ `release` hoặc `main`) |
| `<exclude_dirs>` | Mảng các thư mục nội bộ cần loại bỏ khỏi cây đẩy lên GitHub (ví dụ `@("docs", "reports", "plans")`) |
| `<github_repo_url>` | Link mẫu hướng dẫn thêm remote GitHub (ví dụ `https://github.com/<user>/<repo>.git`) |

## Mã script mẫu (`scripts/push_clean_github.ps1`)

```powershell
# LƯU Ý: Đây là script mẫu, khi viết script cho repo theo yêu cầu của Owner thì cần thay đổi thông số cho phù hợp.
# scripts/push_clean_github.ps1
# <app_name> - Clean GitHub Source Publisher
# Đẩy bản source sạch lên GitHub remote KHÔNG chứa các thư mục nội bộ (<exclude_dirs>),
# đồng thời BẢO TOÀN 100% docs, reports và lịch sử commit ở máy local.

[CmdletBinding(SupportsShouldProcess = $true)]
param(
    # Tên Git remote đích (mặc định: <remote_name>)
    [Parameter(Position = 0)]
    [string]$Remote = "<remote_name>",

    # Danh sách nhánh remote đích để đẩy source sạch (mặc định: <target_branch>)
    [Parameter(Position = 1)]
    [string[]]$Branches = @("<target_branch>"),

    # Các thư mục nội bộ cần loại bỏ khỏi cây đẩy lên GitHub
    [string[]]$ExcludeDirs = @("docs", "reports"),

    # Thông điệp commit tùy chỉnh cho bản xuất sạch
    [string]$CommitMessage,

    # Tạo orphan commit (không có commit cha) để lịch sử quá khứ chứa thư mục nội bộ không bị đẩy lên GitHub
    [bool]$Orphan = $true,

    # Bật force push tường minh (khi $Orphan = $true sẽ tự động dùng --force)
    [switch]$Force,

    # Chế độ chạy thử không đẩy lên remote
    [switch]$DryRun
)

[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$OutputEncoding = [System.Text.Encoding]::UTF8
$ErrorActionPreference = "Stop"

if ($DryRun) {
    $WhatIfPreference = $true
}

Write-Host "[Clean GitHub Publisher] Khởi động kiểm tra an toàn..." -ForegroundColor Cyan

# 1. Kiểm tra thư mục gốc Git
$repoRoot = (git rev-parse --show-toplevel 2>$null)
if (-not $repoRoot) {
    throw "Lỗi: Lệnh phải được chạy bên trong một Git repository hợp lệ."
}
Set-Location -LiteralPath $repoRoot

# 2. Kiểm tra remote tồn tại
$remotes = git remote
if (-not ($remotes -contains $Remote)) {
    Write-Host "Cảnh báo: Remote '$Remote' chưa được cấu hình trên repo này." -ForegroundColor Yellow
    Write-Host "Hướng dẫn: git remote add $Remote <github_repo_url>" -ForegroundColor DarkCyan
    throw "Dừng tiến trình vì thiếu cấu hình remote '$Remote'."
}

# 3. Lấy thông tin HEAD commit hiện tại
$headSha = (git rev-parse HEAD).Trim()
$shortSha = (git rev-parse --short HEAD).Trim()
$timestamp = (Get-Date).ToString("yyyy-MM-dd HH:mm:ss")

if (-not $CommitMessage) {
    $CommitMessage = "Release: sanitized export from commit $shortSha ($timestamp)"
}

Write-Host ">>> Nguồn Local HEAD: $shortSha | Remote Đích: $Remote | Nhánh: $($Branches -join ', ')" -ForegroundColor Gray
Write-Host ">>> Thư mục loại bỏ khỏi GitHub: $($ExcludeDirs -join ', ')" -ForegroundColor DarkYellow

# 4. Tạo Index cô lập (GIT_INDEX_FILE tạm) để lọc sạch mà không đụng vào workspace local
$gitDir = (git rev-parse --git-dir).Trim()
$tempIndex = Join-Path $gitDir ("temp_index_" + [Guid]::NewGuid().ToString("N"))
$prevIndex = $env:GIT_INDEX_FILE

try {
    $env:GIT_INDEX_FILE = $tempIndex

    # Nạp toàn bộ cây HEAD vào index tạm
    git read-tree HEAD
    if ($LASTEXITCODE -ne 0) { throw "Lỗi khi nạp HEAD vào index tạm." }

    # Loại bỏ các thư mục nội bộ khỏi index tạm
    foreach ($dir in $ExcludeDirs) {
        git rm -r --cached --ignore-unmatch --quiet $dir 2>$null
    }

    # Sinh cây sạch (clean tree)
    $cleanTree = (git write-tree).Trim()
    if (-not $cleanTree) { throw "Lỗi: Không thể tạo clean tree object." }

    # Sinh commit sạch (Orphan hoặc nối tiếp HEAD)
    if ($Orphan) {
        $cleanCommit = (git commit-tree $cleanTree -m $CommitMessage).Trim()
    } else {
        $cleanCommit = (git commit-tree $cleanTree -p $headSha -m $CommitMessage).Trim()
    }
    Write-Host "Đã tạo thành công Clean Commit: $cleanCommit" -ForegroundColor Green

    # 5. Đẩy sang các nhánh trên GitHub Remote
    foreach ($branch in $Branches) {
        $refSpec = "${cleanCommit}:refs/heads/${branch}"
        $pushArgs = @("push", $Remote, $refSpec)
        if ($Orphan -or $Force) {
            $pushArgs += "--force"
        }

        if ($PSCmdlet.ShouldProcess("$Remote/$branch", "Git Push clean commit $cleanCommit")) {
            Write-Host "Đang đẩy code sạch sang $Remote/$branch..." -ForegroundColor Cyan
            & git @pushArgs
            if ($LASTEXITCODE -ne 0) {
                throw "Lỗi khi git push sang $Remote/$branch (Exit code: $LASTEXITCODE)"
            }

            # Cập nhật luôn ref local tương ứng để tiện theo dõi
            git update-ref "refs/heads/$branch" $cleanCommit
            Write-Host "Đẩy thành công sang $Remote/$branch!" -ForegroundColor Green
        }
    }
}
finally {
    # 6. Dọn dẹp tuyệt đối biến môi trường và file index tạm
    if ($prevIndex) {
        $env:GIT_INDEX_FILE = $prevIndex
    } else {
        Remove-Item env:GIT_INDEX_FILE -WhatIf:$false -ErrorAction SilentlyContinue
    }
    foreach ($candidate in @($tempIndex, "$tempIndex.lock")) {
        if ($candidate -and (Test-Path -LiteralPath $candidate)) {
            Remove-Item -LiteralPath $candidate -Force -WhatIf:$false -ErrorAction SilentlyContinue
        }
    }
}

Write-Host "`nHOÀN TẤT XUẤT BẢN SOURCE SẠCH LÊN GITHUB!" -ForegroundColor Green
```
