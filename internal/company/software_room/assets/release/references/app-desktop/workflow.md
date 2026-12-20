# Quy trình Phát hành Nhánh 1: `app-desktop` (App / Tool / Desktop App)

Tài liệu này mô tả quy trình 6 bước tự chứa của nhánh **`app-desktop`** (kế thừa chuẩn phát hành App/CLI/Desktop qua GitHub Releases công khai). Trước khi thực thi, bảo đảm đã đọc lõi bất biến (`0..99`, Base-100, ma trận 9 tình huống, `-AllowVersionJump`) trong `ceo-kit release`.

## 1. Quy chuẩn Đặc thù của Nhánh `app-desktop`

1. **Cổng Chống Bypass 2 Nguồn & Khóa Kiểm thử Bắt buộc:**
   - `updater/publish_release_github.ps1` bắt buộc thực thi **Cổng 2 nguồn**:
     - **Nguồn 1 (`change.md` — Fail-Fast cục bộ):** Chạy ngay đầu script trước mọi bước build ở mọi chế độ (`-StageOnly`, `-SkipBuild`, `-DryRun`, full publish); yêu cầu mục version hiện tại phải nằm ở **trên cùng** (khóa chống chèn đáy), không trùng lặp tiêu đề, phải lớn hơn hẳn mục liền trước (`target > prevChangelog` vô điều kiện), và nếu thiếu `-AllowVersionJump` thì bắt buộc `target == Get-NextSequentialVersion(prevChangelog)` (chỉ bỏ qua khi là bản phát hành đầu tiên duy nhất trong `change.md`).
     - **Nguồn 2 (GitHub `releases/latest` — Remote Fail-Closed):** Đối chiếu với bản live mới nhất qua `gh api repos/<release_repo>/releases/latest --jq .tag_name` (HTTP `404` coi là release đầu tiên); cấm lùi số tuyệt đối (`target < live` luôn FAIL kể cả có cờ); nếu `target == live` thì cho qua cổng bước nhảy để bảo toàn retry idempotent (nhưng vẫn giữ cổng immutability cấm ghi đè bản đã live khi publish thật); nếu `target > live` và `target != Get-NextSequentialVersion(live)` thì chặn cứng khi thiếu `-AllowVersionJump`.
   - Cả 3 script build hệ điều hành (`build_windows.ps1`, `build_MAC.ps1`, `build_linux.ps1`) và CI workflow liên quan bắt buộc khóa cứng biên `0..99` (không số `0` dẫn đầu) khi đọc version nguồn.
   - Repo áp dụng quy chuẩn này bắt buộc có unit test khóa biên `0..99` (ví dụ `internal/version/version_test.go`) và bộ kiểm thử PowerShell cô lập bao phủ đầy đủ ma trận 9 tình huống + cổng 2 nguồn (ví dụ `scripts/test_release_version_guard.ps1`).
2. **Quy chuẩn Đặt tên Gói Cài đặt Đồng bộ theo Hệ điều hành (`<os>-<arch>`):**
   - Toàn bộ gói cài đặt phân phối cho mọi hệ điều hành bắt buộc tuân thủ thống nhất `<app_name>-<Version>-<os>-<arch>.<ext>`:
     - **Windows:** `<app_name>-<Version>-windows-<arch>.msi` (ví dụ `<app_name>-2.1.1-windows-amd64.msi`; **cấm tuyệt đối** bỏ trống tên hệ điều hành như `<app_name>-setup-<Version>.msi`).
     - **macOS:** `<app_name>-<Version>-darwin-<arch>.tar.gz` (hoặc `.dmg`/`.pkg` giữ nguyên tiền tố `<app_name>-<Version>-darwin-<arch>`).
     - **Linux:** `<app_name>-<Version>-linux-<arch>.tar.gz` (hoặc `.deb`/`.AppImage` giữ nguyên tiền tố `<app_name>-<Version>-linux-<arch>`).
   - Quy chuẩn này phải đồng nhất 100% giữa script build từng OS, `updater/publish_release_github.ps1`, `checksums.txt`, marker trong `README*.md`, GitHub Release assets (không upload bản sao tên cũ) và client auto-updater.
3. **Danh mục Script Release của Nhánh `app-desktop`:**
   - `scripts/bump_version.ps1`
   - `scripts/build_windows.ps1`
   - `scripts/build_MAC.ps1` *(nếu repo hỗ trợ macOS)*
   - `scripts/build_linux.ps1` *(nếu repo hỗ trợ Linux)*
   - `scripts/push_clean_github.ps1`
   - `updater/publish_release_github.ps1`
   - Đã có sẵn → chạy đúng script của repo. Thiếu → chỉ tạo từ bộ mẫu `app-desktop/*` khi Owner yêu cầu; nếu chưa yêu cầu thì bắt buộc hỏi, cấm tự ý tạo.

## 2. Quy trình 6 Bước Thực hiện Tuần tự

1. **Kiểm tra thay đổi repo & điều kiện đầu vào:**
   - Xem `git log` / diff từ lần release hoặc bump version gần nhất để chuẩn bị nội dung cập nhật `change.md` *(bắt buộc)*.
   - Xác nhận đang đứng đúng nhánh nguồn phát hành (`master` / `main`) và `git status --porcelain` trống `0` dòng.
   - Kiểm tra `gh auth status` đã đăng nhập và `git remote -v` đúng cấu hình.
   - Đọc version hiện tại từ `<version_file>` (phải đạt chuẩn `0..99`), tính đích tuần tự `Get-NextSequentialVersion` (tăng `+1` patch, tự cuốn Base-100 tại `.99`). Chỉ chọn đích nhảy khi có chỉ thị trực tiếp từ Human Owner.
   - Kiểm tra đủ bộ script ở mục 1.3; nếu thiếu thì áp dụng quy tắc hỏi / tạo theo yêu cầu Owner.

2. **Cập nhật `change.md` & Chạy `scripts/bump_version.ps1`:**
   - Thêm mục `## [Version X.Y.Z] - YYYY-MM-DD: <Tiêu đề>` cùng nội dung thay đổi từ Bước 1 vào **đầu** `change.md` (trên mục liền trước, không trùng tiêu đề, không chèn đáy; chưa commit riêng).
   - **Mặc định (tuần tự chuẩn, kể cả tự cuốn `.99`):** Chạy `.\scripts\bump_version.ps1 -Part patch` (hoặc `-Version <NextSeq>`).
   - **Ngoại lệ (chỉ khi có lệnh đích danh của Owner):** Chạy `.\scripts\bump_version.ps1 -Version <X.Y.Z> -AllowVersionJump` (hoặc `-Part minor/major -AllowVersionJump`) và xác nhận log `[WARN] EXPLICIT VERSION JUMP AUTHORIZED (-AllowVersionJump)`.
   - Script kiểm tra biên `0..99`, luật bước nhảy, `change.md`, cập nhật `<version_file>`, đồng bộ `README.md`, `README_EN.md`, `README_VN.md` (marker version & gói `<app_name>-<Version>-windows-<arch>.msi`, cùng resource version như `app.rc` nếu có), chạy bộ test và tạo commit `chore(release): bump version to X.Y.Z`.

3. **Build gói cài đặt chính thức & staging kiểm chứng cục bộ (2-Phase `-StageOnly` hoặc 1-Phase):**
   - **Quy trình 2 pha (ưu tiên khi `updater/publish_release_github.ps1` hỗ trợ `-StageOnly`):**
     - **Pha 1 — Stage & Kiểm chứng cục bộ trong `dist/bin/`:** Chạy `.\updater\publish_release_github.ps1 -StageOnly` *(thêm `-AllowVersionJump` nếu là nhảy version theo lệnh Owner)*. Script kiểm tra `0..99` và Cổng Nguồn 1 (`change.md`) fail-fast (cùng Nguồn 2 khi `gh auth status` sẵn sàng), điều phối build đủ nền tảng (`build_windows.ps1`, `build_linux.ps1`, `build_MAC.ps1`), gom binary (`<app_name>.exe`) + gói `<app_name>-<Version>-<os>-<arch>.<ext>` + `change.md` + `install.sh` + `checksums.txt` hợp nhất vào `dist/bin/`, tự kiểm `--version` và SHA-256, rồi **dừng lại hoàn toàn trước khi chạm public release repo** để chạy thử trực tiếp.
     - *(Lưu ý: chạy lại `.\scripts\build_windows.ps1` không kèm `-Clean` vẫn giữ nguyên gói Linux/macOS cùng version trong `dist/bin/`, chỉ dọn `.msi` cũ/lệch version và cập nhật `checksums.txt`; chỉ truyền `-Clean` khi cần xóa sạch `dist/bin/`).*
   - **Quy trình 1 pha (repo dùng script build tiêu chuẩn chưa có `-StageOnly`):**
     - Windows: `.\scripts\build_windows.ps1` → `<app_name>-<Version>-windows-<arch>.msi` + vet/test + `--version` + `checksums.txt`.
     - macOS *(nếu hỗ trợ)*: `.\scripts\build_MAC.ps1` → `<app_name>-<Version>-darwin-<arch>.tar.gz` + test + SHA-256.
     - Linux *(nếu hỗ trợ)*: `.\scripts\build_linux.ps1` → `<app_name>-<Version>-linux-<arch>.tar.gz` + test + SHA-256.
   - Kiểm tra `git status --porcelain`: nếu build tái tạo asset tracked hợp lệ (ví dụ PDF guide hoặc icon), commit bổ sung ở local trước khi push.

4. **Kiểm tra trước khi xuất bản (`-DryRun`):**
   - Chạy `.\scripts\push_clean_github.ps1 -DryRun` (nếu repo dùng clean push).
   - Nếu dùng 2 pha: chạy thử `.\dist\bin\<app_name>.exe --version` rồi chạy `.\updater\publish_release_github.ps1 -SkipBuild -DryRun` *(kèm `-AllowVersionJump` nếu nhảy version)*; nếu dùng 1 pha: chạy `.\updater\publish_release_github.ps1 -DryRun` *(kèm `-AllowVersionJump` nếu nhảy version)*.
   - Xác nhận pass 100%: Cổng 2 nguồn (`change.md` + `releases/latest`), sạch whitelist, repo đích public, parity `change.md`/`install.sh`, đủ gói `<app_name>-<Version>-<os>-<arch>.<ext>` (gồm Windows `.msi`), khớp SHA-256, `--version` khớp, loại trừ `<app_name>.exe` khỏi asset công khai, và tag `vX.Y.Z` chưa live.

5. **Đẩy source sạch & Pha 2 Xuất bản GitHub Release công khai (`-SkipBuild`):**
   - Chạy `.\scripts\push_clean_github.ps1` (bỏ qua nếu Bước 3 `-StageOnly` đã đẩy đúng `HEAD` sạch và chưa có commit mới).
   - Chạy `.\updater\publish_release_github.ps1 -SkipBuild` *(bắt buộc kèm `-AllowVersionJump` nếu nhảy version)* để thực thi fail-closed cả Cổng Nguồn 1 + Nguồn 2, đọc trực tiếp artifact và `checksums.txt` đã stage ở `dist/bin/`, đẩy cây Zero-Code + tag `vX.Y.Z` lên `<owner>/<release_repo>`, upload đúng asset công khai (duy nhất 1 gói Windows `<app_name>-<Version>-windows-<arch>.msi`, các gói `.tar.gz`, `checksums.txt`, `change.md`, `install.sh` — không upload `<app_name>.exe` hay tên cũ thiếu OS) và publish GitHub Release công khai.

6. **Ghi nhận report & dọn sạch worktree:**
   - Lưu release report vào `reports/` (version cũ → mới, `-AllowVersionJump` + trích dẫn lệnh Owner nếu có, commit SHA bump, `SHA-256` từ `checksums.txt`, link GitHub Release `vX.Y.Z`) và commit hoàn tất trên nhánh nguồn.
   - Chạy `git status --porcelain` xác nhận 0 dòng thay đổi trước khi hoàn tất lane.

## 3. Bộ Script Mẫu Tự chứa của Nhánh `app-desktop`

Chỉ dùng các tài liệu mẫu dưới đây để đối chiếu quy chuẩn hoặc tạo script mới **khi có yêu cầu của Owner**:

| Lệnh nạp tài liệu | Script mẫu tương ứng | Chức năng |
| :--- | :--- | :--- |
| `ceo-kit release app-desktop/bump-version` | `scripts/bump_version.ps1` | Bump version theo khóa `0..99` + tự cuốn Base-100 + `-AllowVersionJump`, đồng bộ `README*.md`, chạy test và tạo commit bump version |
| `ceo-kit release app-desktop/build-windows` | `scripts/build_windows.ps1` | Kiểm tra biên `0..99`, build gói `<app_name>-<Version>-windows-<arch>.msi` và kiểm chứng SHA-256 |
| `ceo-kit release app-desktop/build-mac` | `scripts/build_MAC.ps1` | Kiểm tra biên `0..99`, build gói cài đặt cho macOS và kiểm chứng SHA-256 (nếu repo hỗ trợ macOS) |
| `ceo-kit release app-desktop/build-linux` | `scripts/build_linux.ps1` | Kiểm tra biên `0..99`, build gói cài đặt cho Linux và kiểm chứng SHA-256 (nếu repo hỗ trợ Linux) |
| `ceo-kit release app-desktop/push-clean-github` | `scripts/push_clean_github.ps1` | Đẩy source sạch (loại thư mục nội bộ) lên GitHub mà bảo toàn lịch sử local |
| `ceo-kit release app-desktop/publish-release-github` | `updater/publish_release_github.ps1` | Thực thi Cổng 2 nguồn (`change.md` + `releases/latest`), `-AllowVersionJump`, kiểm tra toàn vẹn SHA-256, `-DryRun` và xuất bản GitHub Release công khai |
