# Support Inbox

Hộp thư hỗ trợ khách hàng thời gian thực, AI soạn nháp để nhân viên duyệt. Go + React, chạy bằng Docker Compose. Dự án để học và ứng tuyển vị trí React + Go. Các mục trong lộ trình đã xong.

Kiến trúc, lý do từng lựa chọn và giới hạn đã biết nằm trong `README.md`. Đọc phần liên quan trước khi sửa:

| Sắp sửa | Đọc |
|---|---|
| Giao diện, câu chữ | `docs/design.md` |
| Endpoint, kiểu dữ liệu | `docs/api.md` |
| Queue, retry, WebSocket | `docs/messaging.md` |
| Email, web chat, trạng thái gửi | `docs/channels.md` |
| Nháp AI, tìm tài liệu, bộ đánh giá | `docs/ai.md` |
| Số đo, cảnh báo | `docs/monitoring.md` |
| Báo cáo, aggregation | `docs/reports.md` |
| Hiệu năng | `docs/load-test.md` |
| Manifest Kubernetes, `k8s/` | `docs/kubernetes.md` |

## Quy ước làm việc

- Trả lời bằng tiếng Việt. Giải thích lý do của mỗi lựa chọn để chủ dự án trình bày được khi phỏng vấn.
- Comment trong code và commit message bằng tiếng Anh. Giao diện, README và docs bằng tiếng Việt.
- Giao diện phải đạt mức production.
- Chỉ commit cục bộ. Không push, deploy hay tạo tài khoản. Hỏi trước khi cài công cụ lên máy.
- Chạy thử thật trước khi báo xong. Nói rõ phần chưa kiểm tra.
- Đổi hành vi thì sửa luôn docs tương ứng trong cùng commit.
- Khi chia việc cho subagent: Opus điều phối, Sonnet viết code, Haiku làm việc cơ học.

## An toàn

- **Không đọc hay in `.env`**: trong đó có key Gemini thật. `docker compose config` cũng in key ra, nên đừng chạy lệnh đó với `.env` của dự án. Cần biết có biến nào thì xem `.env.example`.
- **Chỉ gửi dữ liệu giả tới Gemini.** Ở gói miễn phí, Google được dùng nội dung gửi lên.
- **Project Compose `support-inbox` (cổng 3000) chứa dữ liệu demo đang dùng.** Không `down -v`, không test, không nạp dữ liệu thử vào đó.

## Bộ test riêng

Chạy ở thư mục gốc. Bộ này có volume và cổng riêng nên chạy được cạnh bộ demo:

```powershell
docker compose -p support-inbox-load --env-file loadtest/compose.env up -d --build --wait web worker sender assistant
```

Xong thì dọn:

```powershell
docker compose -p support-inbox-load --env-file loadtest/compose.env down -v
```

- **Chỉ đổi `-p` là chưa đủ.** Compose đọc `.env` ở thư mục gốc cho mọi tên project, nên bộ test sẽ nhận key Gemini thật và bật cả profile trong đó. `--env-file loadtest/compose.env` thay hẳn `.env`. Nếu không dùng file này thì phải đặt `GEMINI_API_KEY` và `COMPOSE_PROFILES` thành rỗng trong một env file khác.
- **Mọi project dùng chung image `support-inbox-backend`.** `--build` ở bộ test đổi luôn image mà bộ demo sẽ dùng ở lần tạo lại container kế tiếp. Container demo đang chạy không bị ảnh hưởng.

## Kiểm tra

Backend, trong `backend/` (Go 1.27). `gofmt -l .` không được in ra gì:

```powershell
gofmt -l .; go vet ./...; go test ./...
```

Integration test, trong `backend/`, cần bộ test riêng đang chạy:

```powershell
$env:TEST_DATABASE_URL='postgres://support:local-only-postgres-password@localhost:5832/support_inbox?sslmode=disable'; $env:TEST_MONGO_URI='mongodb://localhost:27417'; $env:TEST_RABBITMQ_URL='amqp://support:local-only-rabbitmq-password@localhost:6072/'; $env:TEST_REDIS_URL='redis://localhost:6779/0'; go vet -tags integration ./...; go test -tags integration ./internal/integration
```

Frontend, trong `frontend/`:

```powershell
npm run lint; npm run typecheck; npm test; npm run build
```

Test trình duyệt, trong `frontend/`, cần bộ test riêng. Không đặt `BASE_URL` thì nó chạy vào bộ demo và tạo ticket thật ở đó:

```powershell
$env:BASE_URL='http://localhost:3300'; $env:MAILPIT_URL='http://localhost:8325'; npm run e2e
```

Luật cảnh báo, ở thư mục gốc, khi sửa `infra/monitoring/`:

```powershell
docker run --rm -v "${PWD}/infra/monitoring:/etc/prometheus:ro" -w /etc/prometheus --entrypoint promtool prom/prometheus:v3.17.0 test rules alerts_test.yml
```

CI (`.github/workflows/ci.yml`) chạy các bước tương đương, thêm `-race` cho Go.

## Những điều phải giữ

- `intake` không đụng database: nó phải nhận được tin khi database chết. Chỉ trả `202` sau khi RabbitMQ xác nhận.
- `internal/ticket` (PostgreSQL) và `internal/conversation` (MongoDB) không import nhau. Nghiệp vụ nhận tin và trả lời, tức phần ghi vào cả hai database, nằm ở `internal/inbox`.
- Không có transaction chung, nên giữ nguyên thứ tự ghi, dựa vào unique index ở hai bên, và mọi bước phải lặp lại được.
- Redis chỉ giữ thứ được phép mất. Không đặt chống trùng ở đó.
- WebSocket chỉ báo ticket nào vừa đổi, không gửi nội dung. Trình duyệt tải lại qua API.
- AI không bao giờ tự gửi. Nháp phải dẫn nguồn có thật, và nhân viên luôn duyệt.
- AI gắn nhãn ticket trong cùng lượt gọi soạn nháp, và không ghi đè nhãn nhân viên đã đặt.
- Khung chat nhận diện khách bằng cookie đã ký, không bằng email khách tự gõ.
- Nhãn Prometheus không chứa id hay email.
- Dùng `net/http` và SQL viết tay với pgx: không thêm web framework hay ORM.
- Đổi schema bằng file mới trong `backend/migrations/`, không sửa file đã có.
- Component dùng token màu trong `frontend/src/index.css`, không viết mã màu trực tiếp.
