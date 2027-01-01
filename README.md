# Support Inbox

Hộp thư hỗ trợ khách hàng: tin nhắn của khách đổ vào thành ticket, nhân viên xem và trả lời trên một giao diện. Dự án làm trong 4 tuần; **hiện tại là hết tuần 1**, tức là luồng chính, chưa có queue, real time hay AI.

## Chạy thử

Cần Docker Desktop. Một lệnh, không cần tạo file `.env`:

```powershell
docker compose up --build
```

Mở <http://localhost:3000>, đăng nhập bằng tài khoản demo `agent@example.com` / `local-agent-password`.

Nạp 28 hội thoại mẫu qua API (cần Node 24+; chạy lại không sinh bản trùng):

```powershell
node examples/seed-demo.mjs
```

Giả làm khách gửi tin (chạy từ thư mục gốc):

```powershell
curl.exe -i http://localhost:8080/api/inbound/messages -H "X-Inbound-Token: local-inbound-token" -H "Content-Type: application/json" --data-binary "@examples/inbound.json"
```

Lần đầu trả `201`. Chạy lại đúng lệnh đó trả `200` với `"duplicate": true` và không sinh tin mới. Muốn gửi tin khác thì đổi `externalId` trong file.

Mật khẩu và khoá mặc định chỉ dùng trên máy cá nhân; mọi cổng chỉ mở ở `127.0.0.1`. Đổi giá trị bằng cách chép `.env.example` thành `.env`.

## Kiến trúc

```mermaid
flowchart LR
    K[Khách / kênh ngoài] -->|POST /api/inbound/messages| API
    NV[Nhân viên] --> WEB[React, nginx]
    WEB -->|/api| API
    subgraph API[Go API]
        INBOX[inbox] --> TICKET[ticket]
        INBOX --> CONV[conversation]
        AUTH[auth]
    end
    TICKET --> PG[(PostgreSQL)]
    AUTH --> PG
    CONV --> MG[(MongoDB)]
```

| Package | Trách nhiệm |
|---|---|
| `internal/auth` | Nhân viên, đăng nhập, phiên |
| `internal/ticket` | Ticket, chỉ biết PostgreSQL |
| `internal/conversation` | Nội dung tin, chỉ biết MongoDB |
| `internal/inbox` | Nhận tin và trả lời: nơi duy nhất phối hợp hai bên |
| `internal/server` | Lắp ráp và bảng route |

`ticket` và `conversation` không import nhau. `inbox` tự khai báo interface nhỏ cho thứ nó cần, nên unit test dùng được bản giả, và tuần 2 thay lời gọi trực tiếp bằng queue mà ít phải sửa phần nghiệp vụ.

Hợp đồng API: [docs/api.md](docs/api.md). Đặc tả giao diện: [docs/design.md](docs/design.md).

## Vì sao chọn như vậy

**Một tiến trình Go, chưa phải microservices.** Tách sớm khi chưa rõ ranh giới thì phải trả giá cho mạng, deploy và nhất quán dữ liệu mà chưa được gì. Tuần 1 giữ ranh giới ở mức package; tuần 2 tách phần có lý do thật: việc nhận tin phải chịu được tải và lỗi độc lập với giao diện.

**PostgreSQL cho ticket và người dùng.** Dữ liệu có cấu trúc, cần ràng buộc và truy vấn lọc, sắp xếp. Quy tắc "mỗi khách chỉ có một ticket chưa đóng trên mỗi kênh" là một partial unique index, nên hai tin đến cùng lúc không thể tạo hai ticket. Kiểm tra bằng code (đọc rồi ghi) không ngăn được tình huống này.

**MongoDB cho nội dung hội thoại.** Tin được ghi thêm liên tục, đọc theo ticket, và hình dạng sẽ khác nhau khi có thêm kênh, tệp đính kèm hay kết quả AI. Nói thẳng: ở quy mô này, riêng PostgreSQL (kèm cột `JSONB`) là đủ và đơn giản hơn. Dùng hai database ở đây là chủ ý, để học cách giữ nhất quán khi không có transaction chung. Mỗi tin là một document riêng thay vì một mảng trong ticket, vì mảng sẽ lớn mãi và document có giới hạn 16 MB.

**`net/http` thay vì Gin hay Echo.** Từ Go 1.22, router chuẩn đã hỗ trợ method và tham số đường dẫn. Ít dependency và dễ giải thích từng dòng.

**pgx và SQL viết tay thay vì ORM.** Câu lệnh quan trọng nhất (`INSERT ... ON CONFLICT ... WHERE`) nên được nhìn thấy trực tiếp. Đổi lại phải tự viết phần đọc kết quả.

**Migration bằng goose, nhúng trong binary.** API tự chạy migration khi khởi động nên chỉ cần một lệnh. Khi chạy nhiều bản API, nên tách thành một bước riêng trước khi deploy.

**JWT trong cookie `HttpOnly`, `SameSite=Strict`.** JavaScript không đọc được token nên lỗi XSS không lấy được phiên, khác với `localStorage`. `SameSite` chặn trang khác gửi kèm cookie (CSRF). Mỗi request vẫn đọc lại người dùng từ database để tài khoản đã xoá không dùng tiếp được. Hạn chế: đăng xuất chỉ xoá cookie, token đã bị lộ vẫn sống tới khi hết 12 giờ.

**Cursor thay vì `OFFSET`.** Danh sách sắp theo tin mới nhất nên thứ tự đổi liên tục. `OFFSET` dễ lặp hoặc sót dòng khi có tin chen vào và chậm dần ở trang sâu. Cursor gồm `(last_message_at, id)`; `id` để phân biệt các dòng trùng giờ. Ticket vừa có tin mới sẽ nhảy lên trang đầu, nên phải tải lại danh sách mới thấy.

**Tailwind CSS, Radix UI và component để trong repo.** Radix lo phần khó và dễ sai của menu, hộp thoại, tooltip: giữ focus, phím Esc, trình đọc màn hình. Tailwind cùng token màu trong `src/index.css` lo hình thức, nên đổi chế độ tối chỉ là đổi giá trị biến. Các component ở `src/components/ui` viết theo kiểu shadcn: mã nằm trong dự án, sửa được trực tiếp, không bị bó theo giao diện của một bộ UI có sẵn.

**Hộp đang xem và từ khoá nằm trên URL, không nằm trong state.** Tải lại trang, nút quay lại và gửi link cho đồng nghiệp đều giữ đúng ngữ cảnh.

**Tìm kiếm bằng `ILIKE`, chưa có index.** Chỉ tìm trong tên, email, tiêu đề và tin cuối, không tìm toàn bộ hội thoại. Với vài nghìn ticket thì quét tuần tự là đủ; khi chậm thì thêm index `pg_trgm`.

**TanStack Query và polling 5 giây.** Thư viện lo cache, trạng thái tải, lỗi và tải lại. Polling là giải pháp tạm, tuần 2 thay bằng WebSocket.

## Giữ nhất quán giữa hai database

Không có transaction chung, nên dựa vào ba điều: thứ tự ghi cố định, unique index ở cả hai bên, và mọi bước lặp lại được.

**Nhận tin:** (1) tìm tin theo `(channel, externalId)`, có rồi thì trả lại kết quả cũ; (2) tạo hoặc cập nhật ticket; (3) ghi tin.

**Trả lời:** (1) tìm theo `clientMessageId`; (2) ghi tin; (3) chuyển ticket sang `pending`.

| Hỏng ở đâu | Chuyện gì xảy ra |
|---|---|
| Nhận tin: ghi MongoDB lỗi sau khi có ticket | API trả `500`. Kênh gửi lại cùng `externalId`, tin vào đúng ticket đó, không có bản thừa |
| Kênh gửi trùng cùng lúc | Unique index ở MongoDB chỉ cho một bản; các request còn lại nhận kết quả của bản đó |
| Trả lời: chết trước khi cập nhật ticket | Nhân viên bấm gửi lại, cùng `clientMessageId`, nên chỉ bước cập nhật ticket được làm lại |
| Database không phản hồi | Mỗi request có hạn 5 giây, sau đó trả `500` dạng JSON. Giao diện giữ bản nháp để gửi lại |
| Lần gửi lại đến sau khi khách đã nhắn tiếp | Câu `UPDATE` có điều kiện thời gian nên không đè lên tin mới hơn |

Tự xem: chạy `docker compose stop mongo`, bấm gửi một câu trả lời (sẽ báo lỗi), chạy `docker compose start mongo`, rồi bấm gửi lại. Hội thoại chỉ có đúng một bản.

Lỗ hổng còn lại, biết trước và chấp nhận ở tuần 1:

- Nếu bên gửi không bao giờ gửi lại, ticket sẽ có bản xem trước mà thiếu tin. Tuần 2 queue sẽ giữ tin và tự thử lại.
- Ticket bị đóng đúng giữa lúc kiểm tra và lúc ghi thì câu trả lời vẫn được lưu vào ticket đã đóng.
- Đóng rồi mở lại ticket mà chưa có tin mới, sau đó một lần gửi lại đến muộn: ticket chuyển về `pending`.
- Chưa giới hạn số lần đăng nhập sai, chưa phân quyền, chỉ hiển thị 500 tin mới nhất của mỗi ticket.

## Phát triển và test

```powershell
docker compose up -d postgres mongo
```

Backend, chạy trong `backend/` (Go 1.27):

```powershell
go test ./...
```

```powershell
$env:TEST_DATABASE_URL='postgres://support:local-only-postgres-password@localhost:5432/support_inbox?sslmode=disable'; $env:TEST_MONGO_URI='mongodb://localhost:27017'; go test -tags integration ./internal/integration
```

Integration test gọi API thật trên PostgreSQL và MongoDB thật. Mỗi test dùng schema và database riêng rồi tự xoá, không đụng dữ liệu demo. Thiếu biến môi trường thì test báo lỗi thay vì lặng lẽ bỏ qua.

Frontend, chạy trong `frontend/`, sau `npm ci`:

```powershell
npm run lint; npm run typecheck; npm test; npm run build
```

`npm run dev` mở giao diện phát triển, cần API ở cổng 8080.

CI ([.github/workflows/ci.yml](.github/workflows/ci.yml)) chạy song song: unit test backend, integration test với database thật, kiểm tra frontend, và dựng cả bộ bằng Docker Compose.

## Lộ trình

1. **Luồng chính (xong):** nhận tin, tạo ticket, trả lời trên giao diện.
2. **Bất đồng bộ và real time:** RabbitMQ giữa nhận tin và xử lý, retry, dead-letter, chống trùng; Redis; WebSocket thay polling; tách service nhận tin.
3. **AI agent và RAG:** phân loại ticket, soạn nháp trả lời từ tài liệu nội bộ, kèm bộ câu hỏi đánh giá. Nhân viên luôn duyệt trước khi gửi.
4. **Chất lượng:** load test, giám sát, số liệu đo thật trong README.

Kubernetes để sau, khi đã có nhiều service thật sự cần điều phối.
