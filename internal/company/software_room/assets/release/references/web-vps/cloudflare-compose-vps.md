# Hạ tầng Mẫu (`web-vps`): Docker Compose, Cloudflare, `.env` & `.dockerignore`

Tài liệu cung cấp cấu trúc thư mục vận hành trên VPS, mẫu `docker-compose.prod.yml` bọc **Cloudflare Tunnel (mặc định)** kèm **phương án dự phòng DNS Proxy + Firewall**, tách `.env.prod` vs `.env.release` và `.dockerignore` chuẩn cho nhánh **`web-vps`**.

## 1. Cấu trúc Thư mục Vận hành trên VPS (`/opt/<app_name>/`)

```text
/opt/<app_name>/
├── docker-compose.prod.yml   # Cấu hình dịch vụ production
├── .env.prod                 # chmod 600 — secrets cố định, CẤM script deploy sửa
├── .env.release              # Chỉ chứa APP_VERSION=X.Y.Z, do deploy_vps.ps1 ghi atomic
├── staging/                  # Nhận tạm .docker.tar.gz + checksums.txt (xóa sau deploy PASS)
└── backups/                  # Chứa bản backup DB trước migration
```

## 2. Mẫu `docker-compose.prod.yml` (Mặc định: Cloudflare Tunnel — Đóng Port 80/443)

Ưu điểm: Không mở cổng `80`/`443` ra Internet, ẩn IP gốc của VPS, tự động TLS từ Cloudflare Edge tới tunnel.

```yaml
services:
  web:
    image: <app_name>:${APP_VERSION}
    restart: unless-stopped
    env_file:
      - .env.prod
      - .env.release
    expose:
      - "<internal_port>"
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

  # Tùy chọn: bật khi ứng dụng cần database riêng trên VPS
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

- Trên Cloudflare Zero Trust Dashboard → cấu hình Public Hostname `<domain>` trỏ vào `http://web:<internal_port>`.
- Khi `deploy_vps.ps1` chạy `docker compose ... up -d --no-build --no-deps web`, chỉ container `web` được thay mới; `cloudflared` và `db` giữ nguyên phiên kết nối.

## 3. Phương án Dự phòng (Fallback): Cloudflare DNS Proxy + Firewall + Origin Cert

Chỉ dùng khi Owner không chạy `cloudflared`:
1. Bật **DNS Proxy (Orange Cloud)** cho `<domain>` trên Cloudflare.
2. Trên Cloudflare SSL/TLS → chọn chế độ **`Full (Strict)`**, tạo **Origin Certificate** (`origin.pem`, `origin.key`) gắn vào Nginx/Caddy Reverse Proxy trên VPS (chỉ proxy sang `web:<internal_port>`).
3. Khóa Firewall VPS (`ufw` / `iptables`): **chỉ cho phép** dải IP công khai của Cloudflare (IPv4 & IPv6 chính thức từ `cloudflare.com/ips`) kết nối cổng `443`; chặn toàn bộ truy cập trực tiếp từ IP lạ vào `80`/`443` và cổng ứng dụng.

## 4. Tách `.env.prod.example` vs `.env.release`

- **`.env.prod.example`** (commit vào Git làm tài liệu; file `.env.prod` thật chỉ tạo thủ công trên VPS với `chmod 600`):
  ```dotenv
  NODE_ENV=production
  CLOUDFLARE_TUNNEL_TOKEN=<paste-tunnel-token-on-vps>
  DATABASE_URL=<postgres-or-db-url>
  SESSION_SECRET=<strong-random-secret>
  ```
- **`.env.release`** (tạo/cập nhật tự động atomic bởi `deploy_vps.ps1`):
  ```dotenv
  APP_VERSION=1.0.0
  ```

## 5. Mẫu `.dockerignore` Bắt buộc tại Root Repo

Ngăn rò rỉ lịch sử Git, secrets, báo cáo nội bộ và gói build vào Docker image:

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
