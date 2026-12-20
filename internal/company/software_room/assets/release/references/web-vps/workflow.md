# Quy trình Phát hành Nhánh 2: `web-vps` (Website Git PC + GitHub Private → VPS + Cloudflare)

Tài liệu này mô tả quy trình 6 bước tự chứa của nhánh **`web-vps`**. Trước khi thực thi, bảo đảm đã đọc lõi bất biến (`0..99`, Base-100, ma trận 9 tình huống, `-AllowVersionJump`) trong `ceo-kit release`.

## 1. Mô hình Kiến trúc & Quy chuẩn Nhánh `web-vps`

1. **1 Repo GitHub `Private` duy nhất:** Lưu mã nguồn + `change.md` + Git annotated tag `vX.Y.Z`. **Không** dùng GHCR và **không** upload Docker image lên GitHub Releases.
2. **Cổng Chống Bypass 2 Nguồn:**
   - **Nguồn 1 (`change.md` — Fail-Fast cục bộ):** Mục `## [Version X.Y.Z]` phải ở **trên cùng** (chống chèn đáy), không lặp tiêu đề, `target > prevChangelog` vô điều kiện; thiếu `-AllowVersionJump` bắt buộc `target == Get-NextSequentialVersion(prevChangelog)`.
   - **Nguồn 2 (`git ls-remote --tags origin` — Remote Fail-Closed):** Lọc chặt `^refs/tags/v(0|[1-9][0-9]?)\.(0|[1-9][0-9]?)\.(0|[1-9][0-9]?)$` (bỏ qua `^{}`), so sánh bằng `Compare-StrictSemVer`. Không có tag nào coi là bản đầu tiên; lệnh `git ls-remote` lỗi phải fail-closed. Cấm lùi số (`target < remoteLatest` luôn FAIL); nếu `target > remoteLatest` và khác `Next(remoteLatest)` thì chặn cứng khi thiếu `-AllowVersionJump`.
3. **Tách biệt Secrets & Runtime trên VPS (`/opt/<app_name>/`):**
   - `.env.prod` (quyền `600`, chứa DB password, `CLOUDFLARE_TUNNEL_TOKEN`, API secrets): quản trị thủ công trên VPS, **cấm tuyệt đối script deploy ghi đè hoặc sửa**.
   - `.env.release` (chỉ chứa `APP_VERSION=X.Y.Z`): được `deploy_vps.ps1` ghi atomic (`tmp -> mv`).
4. **Danh mục Script của Nhánh `web-vps`:**
   - `scripts/bump_version.ps1` (PC Windows PowerShell)
   - `scripts/build_docker_vps.ps1` (PC Windows PowerShell)
   - `scripts/deploy_vps.ps1` (PC Windows PowerShell + block POSIX `sh -eu` qua SSH)
   - `/opt/<app_name>/docker-compose.prod.yml` + `.env.prod` trên VPS + `.dockerignore` trong repo.
   - Đã có sẵn → chạy đúng script của repo. Thiếu → chỉ tạo từ mẫu `web-vps/*` khi Owner yêu cầu; chưa yêu cầu thì bắt buộc hỏi, cấm tự ý tạo.

## 2. Quy trình 6 Bước Khép kín

1. **Kiểm tra thay đổi repo & điều kiện đầu vào:**
   - Kiểm tra `git log` / diff từ tag `vX.Y.Z` gần nhất để chuẩn bị nội dung `change.md`.
   - Xác nhận đứng đúng nhánh phát hành, `git status --porcelain` trống `0` dòng, remote `origin` là GitHub `Private`, Docker Desktop/Buildx sẵn sàng, SSH tới VPS thông suốt.
   - Đọc version hiện tại từ `<version_file>` (`0..99`), xác định bản kế tiếp tuần tự `Get-NextSequentialVersion` (chỉ nhảy version khi có chỉ thị đích danh từ Human Owner).
   - Xác nhận đủ bộ script nhánh `web-vps`.

2. **Cập nhật `change.md` & Chạy `scripts/bump_version.ps1`:**
   - Chèn `## [Version X.Y.Z] - YYYY-MM-DD: <Tiêu đề>` vào **đầu** `change.md` (chưa commit riêng).
   - Mặc định tuần tự (kể cả tự cuốn `.99`): `.\scripts\bump_version.ps1 -Part patch`.
   - Ngoại lệ theo lệnh Owner: `.\scripts\bump_version.ps1 -Version <X.Y.Z> -AllowVersionJump` (xác nhận log `[WARN] EXPLICIT VERSION JUMP AUTHORIZED (-AllowVersionJump)`).
   - Script kiểm tra Cổng 2 nguồn (`change.md` + `git ls-remote --tags origin`), cập nhật `<version_file>`, chạy bộ test, tạo commit `chore(release): bump version to X.Y.Z` và tạo **local annotated tag `vX.Y.Z`** trên đúng commit đó (**chưa push**).

3. **Build Docker Image cho VPS & Tạo gói `.docker.tar.gz` + SHA-256 (`scripts/build_docker_vps.ps1`):**
   - Chạy `.\scripts\build_docker_vps.ps1 -Arch <amd64|arm64>` *(thêm `-AllowVersionJump` nếu là nhảy version)*.
   - Script khóa: `git status --porcelain` trống 100%, `git rev-parse "vX.Y.Z^{commit}" == git rev-parse HEAD`, chạy lại Cổng 2 nguồn, kiểm tra `.dockerignore` chặn `.git`, `.env*`, `docs/`, `reports/`.
   - Build `--platform linux/<arch>` thành `<app_name>:<Version>`, đóng gói nhị phân an toàn `dist/vps/<app_name>-<Version>-linux-<arch>.docker.tar.gz` và ghi `dist/vps/checksums.txt` SHA-256.

4. **Dry-Run & Triển khai lên VPS (`scripts/deploy_vps.ps1`):**
   - Chạy `.\scripts\deploy_vps.ps1 -DryRun` *(kèm `-AllowVersionJump` nếu nhảy version)* để xác minh: Cổng 2 nguồn, SHA-256 local khớp `checksums.txt`, SSH kết nối thành công, `/opt/<app_name>/.env.prod` và `docker-compose.prod.yml` tồn tại.
   - Chạy `.\scripts\deploy_vps.ps1` *(kèm `-AllowVersionJump` nếu nhảy version)*:
     - SCP `.docker.tar.gz` + `checksums.txt` vào `/opt/<app_name>/staging/`.
     - Chạy block POSIX `sh -eu` (chuẩn hóa LF) trên VPS: `sha256sum -c` (fail-closed) → `docker load` → backup DB vào `/opt/<app_name>/backups/` nếu có migration → ghi atomic `.env.release` → `docker compose --env-file .env.prod --env-file .env.release -f docker-compose.prod.yml up -d --no-build --no-deps <web_service>` (không làm đứt `cloudflared` hay `db`) → active healthcheck `/health` + kiểm tra version live.
     - Nếu healthcheck thất bại: **auto-rollback** `.env.release` về `PREV_VERSION`, restart `web`, xác nhận health sau rollback, thoát mã lỗi khác `0`.
     - Nếu PASS: xóa tệp tạm `staging/`, dọn image cũ quá `2–3` bản (bảo vệ `$Version` và `$PREV_VERSION`).

5. **Đẩy Branch & Tag `vX.Y.Z` lên GitHub `Private` SAU KHI Deploy PASS (Option A + 3 Khóa Biên):**
   - Chỉ chạy khi Bước 4 PASS 100%:
     ```powershell
     git push origin <branch>
     git push origin refs/tags/vX.Y.Z
     git ls-remote --tags origin refs/tags/vX.Y.Z
     ```
   - Đối chiếu SHA tag trên remote khớp tuyệt đối với local tag `vX.Y.Z`.
   - **Khóa biên 1 (Deploy fail / Rollback):** Nếu chỉ sửa hạ tầng (code không đổi) → retry `deploy_vps.ps1` idempotent. Nếu phải sửa code → **chỉ** được di chuyển local tag `vX.Y.Z` khi `git ls-remote --tags origin refs/tags/vX.Y.Z` **rỗng**; **cấm tuyệt đối** force-push tag đã tồn tại trên remote.
   - **Khóa biên 2 (Push lỗi mạng sau Deploy PASS):** Không rollback VPS đang chạy khỏe; retry `git push` cho tới khi remote tag SHA khớp mới chốt release.
   - **Khóa biên 3 (Tách Commit Report khỏi Tag):** Tag `vX.Y.Z` luôn ghim cố định vào commit bump/build, không gắn lại lên commit report.

6. **Ghi nhận Report & Chốt sổ Worktree:**
   - Lưu release report vào `reports/` (nếu repo áp dụng), commit lên `<branch>`, chạy `git push origin <branch>`, và xác nhận `git status --porcelain` trống `0` dòng.

## 3. Tài liệu Mẫu Tự chứa của Nhánh `web-vps`

| Lệnh nạp tài liệu | Mục đích |
| :--- | :--- |
| `ceo-kit release web-vps/bump-version` | Script mẫu `scripts/bump_version.ps1` (khóa `0..99`, Base-100, Cổng 2 nguồn `change.md` + `git ls-remote --tags`, tạo local annotated tag `vX.Y.Z`) |
| `ceo-kit release web-vps/build-docker-vps` | Script mẫu `scripts/build_docker_vps.ps1` (`--platform`, nén `.docker.tar.gz` an toàn PowerShell 5.1/7 bằng `GZipStream`, `checksums.txt`) |
| `ceo-kit release web-vps/deploy-vps` | Script mẫu `scripts/deploy_vps.ps1` (`-DryRun`, SCP/SSH chuẩn hóa LF, `sha256sum -c`, backup DB, atomic `.env.release`, healthcheck & auto-rollback) |
| `ceo-kit release web-vps/cloudflare-compose-vps` | Mẫu `docker-compose.prod.yml`, `cloudflared` Tunnel / Fallback Proxy+Firewall, `.env.prod.example`, `.env.release`, `.dockerignore` |
