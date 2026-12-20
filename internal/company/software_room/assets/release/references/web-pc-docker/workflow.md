# Quy trình Phát hành Nhánh 3: `web-pc-docker` (Website Git PC + GitHub Private → Local PC Docker + Cloudflare)

Tài liệu này mô tả quy trình 6 bước tự chứa của nhánh **`web-pc-docker`** (chạy Docker trực tiếp trên PC nhà làm server, bọc **Cloudflare Tunnel bắt buộc**). Trước khi thực thi, bảo đảm đã đọc lõi bất biến (`0..99`, Base-100, ma trận 9 tình huống, `-AllowVersionJump`) trong `ceo-kit release`.

## 1. Mô hình Kiến trúc & Quy chuẩn Nhánh `web-pc-docker`

1. **1 Repo GitHub `Private` duy nhất:** Lưu mã nguồn + `change.md` + Git annotated tag `vX.Y.Z`. Không dùng GHCR và không đẩy Docker image lên GitHub Releases.
2. **Tách cứng Thư mục Vận hành (`<runtime_dir>`) khỏi Thư mục Mã nguồn Git (`<code_dir>`):**
   - Ví dụ `<code_dir> = G:\projects\<app_name>`, `<runtime_dir> = D:\runtime\<app_name>`.
   - **Cấm tuyệt đối** đặt `<runtime_dir>` trùng hoặc nằm bên trong repo Git (tránh rò `.env.prod` và dữ liệu production vào Git).
   - `<runtime_dir>\.env.prod` chỉ quản trị thủ công ngoài Git (**cấm script deploy sửa hay ghi đè**); `<runtime_dir>\.env.release` chỉ lưu `APP_VERSION=X.Y.Z` được ghi atomic.
3. **Cloudflare Tunnel Bắt buộc:** Không mở port router nhà, không cần IP tĩnh, không lộ IP nhà; toàn bộ container gắn `restart: unless-stopped`.
4. **Cổng Chống Bypass 2 Nguồn:**
   - **Nguồn 1 (`change.md` — Fail-Fast cục bộ):** Mục `## [Version X.Y.Z]` ở **trên cùng**, không lặp tiêu đề, `target > prevChangelog`; thiếu `-AllowVersionJump` bắt buộc `target == Get-NextSequentialVersion(prevChangelog)`.
   - **Nguồn 2 (`git ls-remote --tags origin` — Remote Fail-Closed):** Lọc chặt `^refs/tags/v(0|[1-9][0-9]?)\.(0|[1-9][0-9]?)\.(0|[1-9][0-9]?)$` (bỏ qua `^{}`), so sánh bằng `Compare-StrictSemVer`; lỗi kết nối phải fail-closed.
5. **Danh mục Script của Nhánh `web-pc-docker`:**
   - `scripts/bump_version.ps1`
   - `scripts/build_docker_pc.ps1`
   - `scripts/deploy_pc_docker.ps1`
   - `<runtime_dir>\docker-compose.prod.yml` + `<runtime_dir>\.env.prod` + `.dockerignore` trong repo.
   - Đã có sẵn → chạy đúng script của repo. Thiếu → chỉ tạo từ mẫu `web-pc-docker/*` khi Owner yêu cầu; chưa yêu cầu thì bắt buộc hỏi, cấm tự ý tạo.

## 2. Quy trình 6 Bước Khép kín

1. **Kiểm tra thay đổi repo & điều kiện đầu vào:**
   - Xem `git log` / diff từ tag `vX.Y.Z` gần nhất để viết `change.md`.
   - Xác nhận đúng nhánh phát hành, `git status --porcelain` trống `0` dòng, remote `origin` là GitHub `Private`, Docker Engine cục bộ đang chạy, và `<runtime_dir>` tách biệt hoàn toàn khỏi repo Git.
   - Đọc version hiện tại (`0..99`) và xác định đích tuần tự `Get-NextSequentialVersion` (chỉ nhảy version khi có chỉ thị đích danh từ Human Owner).

2. **Cập nhật `change.md` & Chạy `scripts/bump_version.ps1`:**
   - Chèn `## [Version X.Y.Z] - YYYY-MM-DD: <Tiêu đề>` vào **đầu** `change.md` (chưa commit riêng).
   - Mặc định tuần tự (kể cả tự cuốn `.99`): `.\scripts\bump_version.ps1 -Part patch`.
   - Ngoại lệ theo lệnh Owner: `.\scripts\bump_version.ps1 -Version <X.Y.Z> -AllowVersionJump` (xác nhận log `[WARN] EXPLICIT VERSION JUMP AUTHORIZED (-AllowVersionJump)`).
   - Script kiểm tra Cổng 2 nguồn (`change.md` + `git ls-remote --tags origin`), cập nhật `<version_file>`, chạy bộ test, commit `chore(release): bump version to X.Y.Z` và tạo **local annotated tag `vX.Y.Z`** trên đúng commit đó (**chưa push**).

3. **Build Local Docker Image & Smoke Test Cô lập (`scripts/build_docker_pc.ps1`):**
   - Chạy `.\scripts\build_docker_pc.ps1` *(thêm `-AllowVersionJump` nếu là nhảy version)*.
   - Script khóa: `git status --porcelain` trống 100%, `HEAD == vX.Y.Z^{commit}`, Cổng 2 nguồn, kiểm tra `.dockerignore`.
   - Build trực tiếp local image `<app_name>:<Version>` (không cần nén `.tar.gz`), chạy container smoke test cô lập trên `127.0.0.1:<SmokeTestPort>` kiểm tra `/health` + version rồi dọn container ngay trong khối `finally`.

4. **Dry-Run & Triển khai tại PC Docker (`scripts/deploy_pc_docker.ps1`):**
   - Chạy `.\scripts\deploy_pc_docker.ps1 -RuntimeDir "<runtime_dir>" -DryRun` *(kèm `-AllowVersionJump` nếu nhảy version)* để kiểm tra: `<runtime_dir>` tách khỏi repo Git, `.env.prod` & `docker-compose.prod.yml` tồn tại, image `<app_name>:<Version>` sẵn sàng cục bộ, Cổng 2 nguồn PASS.
   - Chạy deploy thật (bỏ `-DryRun`):
     - Không chạm `.env.prod`; chạy hook backup DB/data ngoài Git nếu có migration.
     - Lưu `PREV_VERSION`, ghi atomic `<runtime_dir>\.env.release`.
     - Chạy `docker compose --project-directory $RuntimeDir --env-file (Join-Path $RuntimeDir ".env.prod") --env-file (Join-Path $RuntimeDir ".env.release") -f (Join-Path $RuntimeDir "docker-compose.prod.yml") up -d --no-build --no-deps <web_service>` (giữ `cloudflared` và `db` sống liên tục).
     - Kiểm tra health cục bộ + domain live qua Cloudflare; nếu lỗi, **auto-rollback nhanh (~3 giây)** về `PREV_VERSION` và thoát mã lỗi khác `0`.
     - Thành công: dọn image cũ giữ `2–3` bản gần nhất (bảo vệ `$Version` và `$PREV_VERSION`).

5. **Đẩy Branch & Tag `vX.Y.Z` lên GitHub `Private` SAU KHI Deploy PASS (Option A + 3 Khóa Biên):**
   - Chỉ chạy khi Bước 4 PASS 100%:
     ```powershell
     git push origin <branch>
     git push origin refs/tags/vX.Y.Z
     git ls-remote --tags origin refs/tags/vX.Y.Z
     ```
   - Đối chiếu SHA tag trên remote khớp local tag `vX.Y.Z`.
   - **Khóa biên 1 (Deploy fail / Rollback):** Sửa cấu hình hạ tầng (code không đổi) → retry `deploy_pc_docker.ps1` idempotent. Sửa code → **chỉ** được di chuyển local tag `vX.Y.Z` khi `git ls-remote --tags origin refs/tags/vX.Y.Z` **rỗng**; **cấm tuyệt đối** force-push tag đã tồn tại trên remote.
   - **Khóa biên 2 (Push lỗi mạng sau Deploy PASS):** Không rollback PC server đang sống khỏe; retry `git push` cho tới khi remote tag SHA khớp mới chốt release.
   - **Khóa biên 3 (Tách Commit Report khỏi Tag):** Tag `vX.Y.Z` luôn ghim cố định vào commit bump/build.

6. **Ghi nhận Report & Chốt sổ Worktree:**
   - Lưu release report vào `reports/` (nếu repo áp dụng), commit lên `<branch>`, chạy `git push origin <branch>`, và xác nhận `git status --porcelain` trống `0` dòng.

## 3. Tài liệu Mẫu Tự chứa của Nhánh `web-pc-docker`

| Lệnh nạp tài liệu | Mục đích |
| :--- | :--- |
| `ceo-kit release web-pc-docker/bump-version` | Script mẫu `scripts/bump_version.ps1` tự chứa (khóa `0..99`, Base-100, Cổng 2 nguồn `change.md` + `git ls-remote --tags`, tạo local annotated tag `vX.Y.Z`) |
| `ceo-kit release web-pc-docker/build-docker-pc` | Script mẫu `scripts/build_docker_pc.ps1` (khóa `HEAD == vX.Y.Z`, build local image & ephemeral smoke test) |
| `ceo-kit release web-pc-docker/deploy-pc-docker` | Script mẫu `scripts/deploy_pc_docker.ps1` (khóa tách `<runtime_dir>`, full paths `--env-file`/`-f`, atomic `.env.release`, healthcheck & auto-rollback ~3s) |
| `ceo-kit release web-pc-docker/cloudflare-compose-pc` | Mẫu `docker-compose.prod.yml` + `cloudflared` Tunnel bắt buộc, `restart: unless-stopped`, tách `<code_dir>`/`<runtime_dir>`, `.env`, `.dockerignore` & checklist backup ngoài Git |
