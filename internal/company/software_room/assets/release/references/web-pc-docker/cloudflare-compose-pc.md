# Hạ tầng Mẫu (`web-pc-docker`): Docker Compose, Cloudflare Tunnel, Tách Thư mục & Backup

Tài liệu cung cấp cấu trúc thư mục tách biệt giữa mã nguồn Git và thư mục vận hành PC host, mẫu `docker-compose.prod.yml` bọc **Cloudflare Tunnel bắt buộc**, tách `.env.prod` vs `.env.release`, `.dockerignore` và checklist vận hành/backup cho nhánh **`web-pc-docker`**.

## 1. Cấu trúc Tách biệt Code Git vs Runtime Host (Bắt buộc)

```text
G:\projects\<app_name>\           # <code_dir> — Git repo (push lên GitHub Private)
├── Dockerfile
├── .dockerignore                 # Chặn .git, .env*, docs/, reports/, dist/
├── change.md
└── scripts/
    ├── bump_version.ps1
    ├── build_docker_pc.ps1
    └── deploy_pc_docker.ps1

D:\runtime\<app_name>\            # <runtime_dir> — NGOÀI Git hoàn toàn
├── docker-compose.prod.yml       # Cấu hình production chạy tại PC
├── .env.prod                     # Secrets thật (chỉ sửa tay, CẤM script deploy chạm)
├── .env.release                  # Chỉ chứa APP_VERSION=X.Y.Z (do deploy_pc_docker.ps1 ghi atomic)
└── backups\                      # Snapshot định kỳ trước migration (đồng bộ thêm ra ổ/cloud ngoài)
```

## 2. Mẫu `docker-compose.prod.yml` (Cloudflare Tunnel Bắt buộc)

- **Không mở port router nhà**, **không cần IP tĩnh**, **không lộ IP công cộng của PC**.
- Toàn bộ dịch vụ bật `restart: unless-stopped` để tự khởi động lại sau khi PC reboot.
- Dịch vụ `web` chỉ lắng nghe trên mạng nội bộ Docker (và tùy chọn bind duy nhất `127.0.0.1:<local_port>:<internal_port>` để script `deploy_pc_docker.ps1` gọi healthcheck cục bộ).

```yaml
services:
  web:
    image: <app_name>:${APP_VERSION}
    restart: unless-stopped
    env_file:
      - .env.prod
      - .env.release
    ports:
      - "127.0.0.1:<local_port>:<internal_port>"
    healthcheck:
      test: ["CMD-SHELL", "wget -qO- http://127.0.0.1:<internal_port>/health || exit 1"]
      interval: 15s
      timeout: 5s
      retries: 3
      start_period: 15s
    networks:
      - app_net

  cloudflared:
    image: cloudflare/cloudflared:latest
    restart: unless-stopped
    command: tunnel --no-autoupdate run
    environment:
      - TUNNEL_TOKEN=${CLOUDFLARE_TUNNEL_TOKEN}
    networks:
      - app_net

  # Tùy chọn: bật khi ứng dụng cần database trên PC host
  # db:
  #   image: postgres:16-alpine
  #   restart: unless-stopped
  #   env_file: [.env.prod]
  #   volumes:
  #     - db_data:/var/lib/postgresql/data
  #   networks:
  #     - app_net

networks:
  app_net:
    driver: bridge

# volumes:
#   db_data:
```

- Trên Cloudflare Zero Trust Dashboard → tạo Tunnel, lấy `CLOUDFLARE_TUNNEL_TOKEN` điền vào `<runtime_dir>\.env.prod`, và cấu hình Public Hostname `<domain>` trỏ vào `http://web:<internal_port>`.
- Lệnh `docker compose --project-directory <runtime_dir> --env-file ... up -d --no-build --no-deps web` chỉ thay container `web`, giữ `cloudflared` và `db` hoạt động liên tục.

## 3. Tách `.env.prod.example` vs `.env.release` & `.dockerignore`

- **`.env.prod.example`** (commit vào `<code_dir>` làm mẫu; `.env.prod` thật đặt tại `<runtime_dir>` ngoài Git):
  ```dotenv
  NODE_ENV=production
  CLOUDFLARE_TUNNEL_TOKEN=<paste-tunnel-token-in-runtime-dir>
  DATABASE_URL=<db-connection-string>
  SESSION_SECRET=<strong-random-secret>
  ```
- **`.env.release`** (đặt tại `<runtime_dir>`, cập nhật atomic bởi `deploy_pc_docker.ps1`):
  ```dotenv
  APP_VERSION=1.0.0
  ```
- **`.dockerignore`** (bắt buộc ở gốc `<code_dir>`):
  ```dockerignore
  .git
  .gitignore
  .env
  .env.*
  docs/
  Docs/
  reports/
  Reports/
  dist/
  scripts/
  .tmp/
  *.md
  ```

## 4. Checklist Vận hành PC Server & Backup Ngoài Git

1. Bật tự khởi động **Docker Desktop / WSL2** cùng Windows (và cấu hình power plan không ngủ/hibernate PC server).
2. Không đặt thư mục upload/database/secrets bên trong `<code_dir>`.
3. Thiết lập lịch backup định kỳ (Windows Task Scheduler) sao lưu Docker volumes (`db_data`, uploads) và bản mã hóa `.env.prod` ra **ổ cứng phụ hoặc cloud storage ngoài Git**.
