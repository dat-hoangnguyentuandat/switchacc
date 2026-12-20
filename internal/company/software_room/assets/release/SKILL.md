---
name: release
description: Use when bumping versions, packaging/building artifacts, deploying web Docker services, pushing tags, or publishing official releases across app-desktop, web-vps, or web-pc-docker branches.
---

# Hướng dẫn Release (Release Lane)

Lane `release` là **1 lane duy nhất** đảm nhiệm trọn vẹn quy trình phát hành chính thức cho dự án theo **3 nhánh độc lập tự chứa** (`app-desktop`, `web-vps`, `web-pc-docker`). Không kéo `coder`, `qa`, hay `supervisor` vào bên trong quy trình release.

## 1. Nguyên tắc & Ranh giới Bắt buộc (Lõi Chung cho Cả 3 Nhánh)

1. **1 lane duy nhất đảm nhiệm toàn bộ việc release:** Thực hiện khép kín mọi bước phát hành trong lane này; không tách hoặc mở thêm lane `coder`, `qa`, `supervisor`.
2. **Không đọc `AGENTS.md`:** Bỏ qua việc đọc `AGENTS.md` khi vận hành lane `release`.
3. **Không sửa code sản phẩm & không sửa tài liệu:** Tuyệt đối cấm sửa code logic sản phẩm, test logic, `Docs/*`, hoặc nội dung tài liệu hướng dẫn/`README` (chỉ được cập nhật mục version mới trong `change.md` hoặc file changelog theo bước release, các file version/marker do script bump tự đồng bộ, asset build tracked tái tạo hợp lệ, script release khi Owner yêu cầu, và report release cuối lane).
4. **Quy tắc Quản lý Phiên bản Bất biến (`x.y.z`, `0..99`), Tự cuốn Cơ số 100 & Cờ `-AllowVersionJump`:**
   - **Biên giá trị chuẩn tắc tuyệt đối (`0 <= x, y, z <= 99`):** Mọi phiên bản trong file version nguồn và tham số phát hành bắt buộc khớp chính xác 3 nhóm số nguyên không có số `0` dẫn đầu:
     ```regex
     ^(?<maj>0|[1-9][0-9]?)\.(?<min>0|[1-9][0-9]?)\.(?<pat>0|[1-9][0-9]?)$
     ```
     - Hợp lệ: `0.0.0`, `1.5.6`, `2.1.0`, `2.1.99`, `2.99.99`, `99.99.99`.
     - Bị từ chối tuyệt đối: số `0` dẫn đầu (`01.0.0`, `2.01.0`, `2.1.00`), thành phần `>= 100` (`1.5.100`, `1.100.0`, `100.0.0`), tiền tố `v` hoặc hậu tố pre-release trong file version nguồn (`v2.1.0`, `2.1`, `2.1.0-rc1`).
   - **Bước tuần tự mặc định (`Get-NextSequentialVersion` — Tự cuốn Base-100 tại `.99`):**
     - `z < 99` → `x.y.(z + 1)` (`1.5.6 → 1.5.7`)
     - `z == 99 && y < 99` → `x.(y + 1).0` (`1.5.99 → 1.6.0` — tự cuốn, không cần `-AllowVersionJump`)
     - `z == 99 && y == 99 && x < 99` → `(x + 1).0.0` (`1.99.99 → 2.0.0` — tự cuốn, không cần `-AllowVersionJump`)
     - `99.99.99` → **CHẶN CỨNG TUYỆT ĐỐI (FAIL)** — không cờ nào vượt được trần `99`.
   - **Ma trận Khóa Phiên bản 9 Tình huống (Trung lập theo Nhánh):**

     | # | Tình huống (`old → new`) | Mặc định (không có cờ) | Có `-AllowVersionJump` *(chỉ khi Owner ra lệnh)* |
     | :---: | :--- | :--- | :--- |
     | 1 | `1.5.6 → 1.5.7` (`-Part patch` / `-Version 1.5.7`) | **CHO PHÉP** | **CHO PHÉP** |
     | 2 | `1.5.99 → 1.6.0` / `1.99.99 → 2.0.0` (tự cuốn tại `99`) | **CHO PHÉP** (`-Part patch` tự cuốn, không cần cờ nhảy) | **CHO PHÉP** |
     | 3 | `2.1.0 → 2.1.2` (nhảy cóc patch) | **CHẶN CỨNG (FAIL)** | **CHO PHÉP** *(in `[WARN]` rõ)* |
     | 4 | `2.1.0 → 2.2.0` (`-Part minor` / nhảy minor sớm) | **CHẶN CỨNG (FAIL)** | **CHO PHÉP** *(in `[WARN]` rõ)* |
     | 5 | `2.1.0 → 3.0.0` (`-Part major` / nhảy thẳng major hoặc đích `X.Y.Z`) | **CHẶN CỨNG (FAIL)** | **CHO PHÉP** *(in `[WARN]` rõ)* |
     | 6 | Vượt trần `99` (`1.5.100`, `1.100.0`, `100.0.0`), quá `99.99.99`, hoặc số `0` dẫn đầu (`01.0.0`, `2.01.0`) | **CHẶN CỨNG (FAIL)** | **CHẶN CỨNG (FAIL)** *(không cờ nào vượt được trần `99`)* |
     | 7 | Giữ nguyên hoặc lùi số (`2.1.0 → 2.1.0`, `2.1.0 → 2.0.9`) | **CHẶN CỨNG (FAIL)** | **CHẶN CỨNG (FAIL)** *(cấm tuyệt đối lùi/trùng version)* |
     | 8 | Sửa tay file version bỏ qua `bump_version.ps1` rồi chạy build/deploy/publish | **CHẶN CỨNG (FAIL)** *(Cổng 2 nguồn: Nguồn 1 `change.md` + Nguồn 2 remote: `releases/latest` với `app-desktop` hoặc `git ls-remote --tags origin` với `web-vps`/`web-pc-docker`)* | **CHO PHÉP** *(chỉ khi truyền `-AllowVersionJump` theo lệnh Owner và đạt `0..99`, `target > prevChangelog`, `target >= remoteLatest`)* |
     | 9 | Retry idempotent cho đúng bản đang phát hành/triển khai lại (`Next(prevChangelog) == AppVersion` và chưa ghi đè bản đã live) | **CHO PHÉP** *(bảo toàn tính idempotent khi retry)* | **CHO PHÉP** |

   - **Các lệnh cấm chống bypass tuyệt đối đối với AI / Release Lane:**
     - **Cấm tuyệt đối** AI hoặc lane tự suy diễn từ `git diff`, số lượng tính năng hay thay đổi kiến trúc để tự ý nhảy `minor`, nhảy `major`, nhảy cóc `patch`, hoặc tự truyền `-AllowVersionJump` khi chưa có chỉ thị đích danh trực tiếp từ Human Owner.
     - **Cấm tuyệt đối** sửa tay trực tiếp file version nguồn (`internal/version/version.go`, `package.json`, `Cargo.toml`, ...) nhằm lách `scripts/bump_version.ps1`.
     - **Cấm tuyệt đối** sửa giả lịch sử `change.md`, xóa bớt mục cũ, lặp tiêu đề version, hoặc chèn mục version mới xuống cuối file `change.md` để đánh lừa bộ kiểm tra.
     - Khi Human Owner ra lệnh đích danh nhảy version tới `X.Y.Z` (hoặc `-Part minor` / `-Part major`), lane **bắt buộc** truyền `-AllowVersionJump` **đồng bộ xuyên suốt** từ `bump_version.ps1` tới mọi pha build/deploy/publish của nhánh đang chạy, kèm log `[WARN] EXPLICIT VERSION JUMP AUTHORIZED (-AllowVersionJump)`.
5. **Quy tắc Script của Repository:**
   - **Đã có đủ script của đúng nhánh đang vận hành:** Bắt buộc chạy đúng bộ script sẵn có của repo đó.
   - **Chưa có script (hoặc còn thiếu):** Chỉ được tạo mới từ bộ mẫu trong **đúng nhánh đó** (`app-desktop/*`, `web-vps/*`, hoặc `web-pc-docker/*`) **khi Human Owner yêu cầu**, bảo toàn 100% khóa `0..99`, Base-100, `-AllowVersionJump` và Cổng 2 nguồn. **Nếu Owner chưa yêu cầu thì bắt buộc hỏi Owner; tuyệt đối cấm tự ý tạo script hoặc trộn lẫn template giữa 3 nhánh.**

## 2. Bảng Định tuyến 3 Nhánh & Khóa Bắt buộc Hỏi Owner

> **KHÓA VẬN HÀNH BẮT BUỘC (MANDATORY BRANCH CONFIRMATION LOCK):**
> Ngay khi mở lane `release`, kiểm tra tín hiệu thực tế của repository (`Dockerfile`, `docker-compose*.yml`, `installer/`, `scripts/deploy_vps.ps1`, `scripts/deploy_pc_docker.ps1`, `updater/publish_release_github.ps1`, loại sản phẩm, remote GitHub).
> **Nếu repository chưa xác định rõ loại sản phẩm (App/Desktop vs Website) HOẶC chưa xác định rõ đích triển khai Website (VPS vs Local PC Docker) — TUYỆT ĐỐI DỪNG NGAY và hỏi Human Owner xác nhận chính xác 1 trong 3 nhánh dưới đây trước khi chạy bất kỳ lệnh nào.**

Định danh tài liệu của lane `release` sử dụng chuẩn **2 cấp `<branch>/<name>`** (không tồn tại alias 1 cấp cũ). Sau khi xác định đúng nhánh, **nạp ngay `workflow` của nhánh đó** rồi mới nạp các script mẫu cần thiết cùng nhánh:

| Nhánh | Loại sản phẩm & Mô hình triển khai | Lệnh nạp Workflow bắt buộc | Tài liệu tham chiếu tự chứa cùng nhánh |
| :--- | :--- | :--- | :--- |
| **`app-desktop`** | App / CLI Tool / Desktop App phát hành bộ cài (`.msi`, `.tar.gz`, `.dmg`, ...) qua GitHub Releases công khai | `ceo-kit release app-desktop/workflow` | `app-desktop/bump-version`, `app-desktop/build-windows`, `app-desktop/build-mac`, `app-desktop/build-linux`, `app-desktop/push-clean-github`, `app-desktop/publish-release-github` |
| **`web-vps`** | Website dùng Git PC + 1 repo GitHub `Private` (code + tag `vX.Y.Z`) → build Docker image, đóng `.docker.tar.gz` + SHA-256, SCP/SSH deploy lên VPS bọc Cloudflare | `ceo-kit release web-vps/workflow` | `web-vps/bump-version`, `web-vps/build-docker-vps`, `web-vps/deploy-vps`, `web-vps/cloudflare-compose-vps` |
| **`web-pc-docker`** | Website dùng Git PC + 1 repo GitHub `Private` (code + tag `vX.Y.Z`) → build Docker image cục bộ và deploy trực tiếp tại PC nhà làm server (thư mục vận hành tách khỏi repo Git) bọc Cloudflare Tunnel | `ceo-kit release web-pc-docker/workflow` | `web-pc-docker/bump-version`, `web-pc-docker/build-docker-pc`, `web-pc-docker/deploy-pc-docker`, `web-pc-docker/cloudflare-compose-pc` |

*Lưu ý tự chứa:* Mỗi nhánh độc lập hoàn toàn (`app-desktop`, `web-vps`, `web-pc-docker`). Cấm nạp lẫn hay ghép bước giữa 2 nhánh khác nhau.

## 3. Chốt sổ Cuối Lane (Chung cho Cả 3 Nhánh)

1. Ghi nhận release report vào `reports/` (nếu repo áp dụng), tối thiểu gồm:
   - Nhánh phát hành (`app-desktop` / `web-vps` / `web-pc-docker`) và version `cũ → mới`.
   - Có dùng `-AllowVersionJump` hay không (nếu có, trích dẫn trực tiếp lệnh của Human Owner).
   - Commit SHA bump/build, kết quả SHA-256 (`checksums.txt`) hoặc Docker image tag/digest, kết quả kiểm chứng `--version` / healthcheck `/health` & live domain.
   - Link GitHub Release công khai (`app-desktop`) hoặc kết quả đối chiếu `git ls-remote --tags origin refs/tags/vX.Y.Z` trên GitHub `Private` (`web-vps` / `web-pc-docker`).
2. Commit report hoàn tất trên nhánh nguồn (và `git push origin <branch>` đối với 2 nhánh Web sau khi đã đẩy tag `vX.Y.Z`).
3. Chạy `git status --porcelain` xác nhận **0 dòng thay đổi** trước khi báo cáo hoàn thành lane.
