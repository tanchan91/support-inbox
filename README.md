# Support Inbox

Hộp thư hỗ trợ khách hàng: tin nhắn của khách đổ vào thành ticket, nhân viên xem và trả lời trên một giao diện. Dự án làm trong 4 tuần; **hiện tại là hết tuần 2**: có queue, tự thử lại khi lỗi, cập nhật real time, trả lời khách qua email và web chat; chưa có AI.

## Chạy thử

Cần Docker Desktop. Một lệnh, không cần tạo file `.env`. Lần đầu mất vài phút vì phải tải image:

```powershell
docker compose up --build
```

Mở <http://localhost:3000>, đăng nhập bằng tài khoản demo `agent@example.com` / `local-agent-password`.

Nạp 28 hội thoại mẫu qua API (cần Node 24+; chạy lại không sinh bản trùng):

```powershell
node examples/seed-demo.mjs
```

**Thử web chat:** mở <http://localhost:3000/demo>, bấm nút chat và nhắn như một khách hàng, rồi trả lời ở hộp thư trong tab khác.

**Thử email:** lệnh này giả làm khách gửi thư. Trả lời trong hộp thư rồi xem thư gửi ra ở Mailpit, hộp thư giả tại <http://localhost:8025>.

```powershell
node examples/email-demo.mjs send "Cho mình hỏi về đơn hàng"
```

```powershell
node examples/email-demo.mjs reply "Cảm ơn shop"
```

**Gửi qua webhook chung** (chạy từ thư mục gốc):

```powershell
curl.exe -i http://localhost:3000/api/inbound/messages -H "X-Inbound-Token: local-inbound-token" -H "Content-Type: application/json" --data-binary "@examples/inbound.json"
```

Trả `202`: tin đã nằm an toàn trong queue, worker xử lý ngay sau đó và tin hiện trên giao diện mà không cần tải lại trang. Chạy lại đúng lệnh đó vẫn trả `202` nhưng không sinh tin mới. Muốn gửi tin khác thì đổi `externalId` trong file.

Xem các queue tại <http://localhost:15672> (`support` / `local-only-rabbitmq-password`).

Mật khẩu và khoá mặc định chỉ dùng trên máy cá nhân; mọi cổng chỉ mở ở `127.0.0.1`. Đổi giá trị bằng cách chép `.env.example` thành `.env`.

## Kiến trúc

```mermaid
flowchart LR
    K[Khách / kênh ngoài] --> GW
    NV[Trình duyệt nhân viên] <-->|REST, WebSocket| GW[nginx]
    GW -->|/api/inbound| IN[intake]
    GW <-->|/api| API[api]
    IN -->|confirm rồi mới 202| Q[[inbound.messages]]
    Q --> W[worker]
    W -->|lỗi tạm thời| RT[[retry 5s, 30s, 2m, 10m]]
    RT -->|hết giờ chờ| Q
    W -->|hết lượt, tin hỏng| D[[inbound.dead]]
    W --> PG[(PostgreSQL)]
    W --> MG[(MongoDB)]
    API --> PG
    API --> MG
    W -->|ticket.changed| R((Redis pub/sub))
    API <--> R
    MG -->|tin chờ gửi| S[sender]
    S -->|SMTP| ML[Email khách]
```

Một mã nguồn Go, một image, bốn tiến trình:

| Tiến trình | Trách nhiệm | Chết thì sao |
|---|---|---|
| `intake` | Nhận tin, kiểm tra, đưa vào queue | Kênh ngoài phải gửi lại; nhân viên vẫn làm việc |
| `worker` | Ghi ticket và tin nhắn | Tin chờ trong queue; nhân viên vẫn làm việc |
| `api` | REST và WebSocket cho nhân viên và khung chat | Giao diện ngừng; tin của khách vẫn được nhận và lưu |
| `sender` | Gửi câu trả lời qua email | Câu trả lời chờ ở trạng thái "đang gửi", không mất |

| Package | Trách nhiệm |
|---|---|
| `internal/intake`, `internal/worker` | Hai đầu của queue: nhận vào, và xử lý kèm phân loại lỗi |
| `internal/broker` | Queue, gửi có xác nhận, tự nối lại RabbitMQ |
| `internal/inbound` | Định dạng tin dùng chung của hai đầu |
| `internal/mailparse`, `internal/chattoken` | Đọc thư gốc; phiên của khách trong khung chat |
| `internal/sender`, `internal/mailer` | Lấy tin chờ gửi; soạn thư và nói chuyện với máy chủ SMTP |
| `internal/chat` | Những gì khách được xem trong khung chat |
| `internal/inbox` | Nghiệp vụ nhận tin và trả lời: nơi duy nhất phối hợp hai database |
| `internal/ticket`, `internal/conversation` | Ticket (PostgreSQL) và nội dung tin (MongoDB), không import nhau |
| `internal/realtime`, `internal/ratelimit` | Hai việc dùng Redis: báo thay đổi và đếm đăng nhập sai |
| `internal/auth`, `internal/server`, `internal/app` | Phiên đăng nhập, bảng route, khung khởi động và tắt |

Phần nghiệp vụ trong `inbox` gần như giữ nguyên từ tuần 1: worker gọi đúng hàm mà HTTP handler từng gọi.

Hàng đợi và real time: [docs/messaging.md](docs/messaging.md). Gửi tin, email và web chat: [docs/channels.md](docs/channels.md). Hợp đồng API: [docs/api.md](docs/api.md). Đặc tả giao diện: [docs/design.md](docs/design.md).

## Vì sao chọn như vậy

**Tách tiến trình ở chỗ có lý do.** Nhận tin phải sống sót khi database chết và khi tin đổ về dồn dập, nên `intake` không đụng database. `worker` tách khỏi `api` để tăng số bản xử lý độc lập: `docker compose up -d --scale worker=3`. Nói thẳng: `api` và `worker` vẫn dùng chung database, nên đây chưa phải microservices theo nghĩa mỗi service sở hữu dữ liệu riêng. Tách tiếp lúc này chỉ thêm việc đồng bộ dữ liệu mà không được gì.

**RabbitMQ thay vì Kafka hay Redis.** Việc ở đây là hàng đợi công việc: mỗi tin một người xử lý, `ack` từng tin, hẹn giờ thử lại, tin hỏng để riêng. RabbitMQ có sẵn những thứ đó. Kafka mạnh khi cần đọc lại lịch sử và lưu lượng rất lớn, đổi lại phải tự làm phần thử lại từng tin. Redis Streams làm được nhưng mặc định có thể mất dữ liệu vừa ghi khi máy sập.

**Redis chỉ giữ thứ được phép mất.** Gồm sự kiện báo thay đổi và bộ đếm đăng nhập sai. Chống trùng không đặt ở Redis vì key có thể hết hạn, còn unique index nằm cùng chỗ với dữ liệu. Redis chết thì hệ thống vẫn chạy, chỉ chậm cập nhật hơn.

**Trạng thái "đang gửi" nằm ngay trong tin nhắn, không qua RabbitMQ.** Lưu tin rồi mới đẩy vào queue thì tiến trình có thể chết ở giữa: tin đã lưu mà không bao giờ được gửi. Ở đây nội dung và trạng thái gửi được ghi trong một document nên không thể có cái này mà thiếu cái kia. Đó là ý tưởng của *transactional outbox*. Chiều nhận vẫn cần queue, vì phải nhận được tin khi database chết; chiều gửi thì database chết là không có gì để gửi.

**Khung chat không nhận diện khách bằng email.** Email do khách tự gõ, nên ai gõ email của người khác sẽ đọc được hội thoại của họ. Mỗi phiên chat có một id ngẫu nhiên nằm trong cookie đã ký, và chỉ id đó quyết định khách được xem gì.

**WebSocket chỉ nhắc "ticket 12 vừa đổi", không gửi nội dung.** Trình duyệt tải lại qua API, nên quyền truy cập và định dạng chỉ có một nơi quyết định, và lỡ một sự kiện không làm sai dữ liệu. Server-Sent Events cũng đủ cho việc một chiều này. Chọn WebSocket vì tuần sau có thể cần hai chiều (ai đang xem, đang gõ) và để học phần khó của nó: xác thực lúc bắt tay, client chậm, nối lại.

**PostgreSQL cho ticket và người dùng.** Dữ liệu có cấu trúc, cần ràng buộc và truy vấn lọc, sắp xếp. Quy tắc "mỗi khách chỉ có một ticket chưa đóng trên mỗi kênh" là một partial unique index, nên hai tin đến cùng lúc không thể tạo hai ticket. Kiểm tra bằng code (đọc rồi ghi) không ngăn được tình huống này.

**MongoDB cho nội dung hội thoại.** Tin được ghi thêm liên tục, đọc theo ticket, và hình dạng sẽ khác nhau khi có thêm kênh, tệp đính kèm hay kết quả AI. Nói thẳng: ở quy mô này, riêng PostgreSQL (kèm cột `JSONB`) là đủ và đơn giản hơn. Dùng hai database ở đây là chủ ý, để học cách giữ nhất quán khi không có transaction chung. Mỗi tin là một document riêng thay vì một mảng trong ticket, vì mảng sẽ lớn mãi và document có giới hạn 16 MB.

**`net/http` thay vì Gin hay Echo.** Từ Go 1.22, router chuẩn đã hỗ trợ method và tham số đường dẫn. Ít dependency và dễ giải thích từng dòng.

**pgx và SQL viết tay thay vì ORM.** Câu lệnh quan trọng nhất (`INSERT ... ON CONFLICT ... WHERE`) nên được nhìn thấy trực tiếp. Đổi lại phải tự viết phần đọc kết quả.

**Migration bằng goose, nhúng trong binary.** Service `migrate` chạy một lần rồi thoát, `api` và `worker` chờ nó xong mới khởi động. Nhờ vậy chạy nhiều bản cũng không có hai bản cùng sửa schema.

**JWT trong cookie `HttpOnly`, `SameSite=Strict`.** JavaScript không đọc được token nên lỗi XSS không lấy được phiên, khác với `localStorage`. `SameSite` chặn trang khác gửi kèm cookie (CSRF). Mỗi request vẫn đọc lại người dùng từ database để tài khoản đã xoá không dùng tiếp được. Hạn chế: đăng xuất chỉ xoá cookie, token đã bị lộ vẫn sống tới khi hết 12 giờ.

**Cursor thay vì `OFFSET`.** Danh sách sắp theo tin mới nhất nên thứ tự đổi liên tục. `OFFSET` dễ lặp hoặc sót dòng khi có tin chen vào và chậm dần ở trang sâu. Cursor gồm `(last_message_at, id)`; `id` để phân biệt các dòng trùng giờ. Ticket vừa có tin mới sẽ nhảy lên trang đầu, nên phải tải lại danh sách mới thấy.

**Tailwind CSS, Radix UI và component để trong repo.** Radix lo phần khó và dễ sai của menu, hộp thoại, tooltip: giữ focus, phím Esc, trình đọc màn hình. Tailwind cùng token màu trong `src/index.css` lo hình thức, nên đổi chế độ tối chỉ là đổi giá trị biến. Các component ở `src/components/ui` viết theo kiểu shadcn: mã nằm trong dự án, sửa được trực tiếp, không bị bó theo giao diện của một bộ UI có sẵn.

**Hộp đang xem và từ khoá nằm trên URL, không nằm trong state.** Tải lại trang, nút quay lại và gửi link cho đồng nghiệp đều giữ đúng ngữ cảnh.

**Tìm kiếm bằng `ILIKE`, chưa có index.** Chỉ tìm trong tên, email, tiêu đề và tin cuối, không tìm toàn bộ hội thoại. Với vài nghìn ticket thì quét tuần tự là đủ; khi chậm thì thêm index `pg_trgm`.

**TanStack Query, với polling làm lưới an toàn.** Thư viện lo cache, trạng thái tải, lỗi và tải lại; sự kiện WebSocket chỉ đánh dấu dữ liệu đã cũ. Khi đang nối, polling giãn ra 60 giây. Mất nối thì về 5 giây như tuần 1.

## Giữ nhất quán giữa hai database

Không có transaction chung, nên dựa vào ba điều: thứ tự ghi cố định, unique index ở cả hai bên, và mọi bước lặp lại được.

**Nhận tin:** (1) tìm tin theo `(channel, externalId)`, có rồi thì trả lại kết quả cũ; (2) tạo hoặc cập nhật ticket; (3) ghi tin.

**Trả lời:** (1) tìm theo `clientMessageId`; (2) ghi tin; (3) chuyển ticket sang `pending`.

| Hỏng ở đâu | Chuyện gì xảy ra |
|---|---|
| Nhận tin: ghi MongoDB lỗi sau khi có ticket | Worker chuyển tin sang queue chờ rồi thử lại; tin vào đúng ticket đó, không có bản thừa |
| Worker chết sau khi ghi mà chưa kịp `ack` | RabbitMQ giao lại, worker nhận ra `externalId` đã có và chỉ `ack` |
| Kênh gửi trùng cùng lúc | Unique index ở MongoDB chỉ cho một bản |
| RabbitMQ chết | `intake` trả `503` để kênh gửi lại. Không trả `202` khi chưa chắc tin đã được lưu |
| Hết 4 lần thử lại (khoảng 13 phút) | Tin nằm ở `inbound.dead`, không mất. Sửa xong nguyên nhân thì chạy lệnh dưới đây |
| Trả lời: chết trước khi cập nhật ticket | Nhân viên bấm gửi lại, cùng `clientMessageId`, nên chỉ bước cập nhật ticket được làm lại |
| Gửi email lỗi tạm thời | Thử lại sau 5 giây, 30 giây, 2 phút, 10 phút. Hết lượt thì báo lỗi kèm nút gửi lại |
| Địa chỉ nhận từ chối thư | Báo lỗi ngay, ticket quay về "Cần trả lời" vì khách chưa nhận được gì |
| `sender` chết khi đang gửi | Sau 60 giây tin được nhận lại. Chết đúng lúc máy chủ thư vừa nhận thì khách có thể nhận hai bản |
| Database không phản hồi | Mỗi request có hạn 5 giây, sau đó trả `500` dạng JSON. Giao diện giữ bản nháp để gửi lại |
| Lần gửi lại đến sau khi khách đã nhắn tiếp | Câu `UPDATE` có điều kiện thời gian nên không đè lên tin mới hơn |

Tự xem: chạy `docker compose stop mongo`, bấm gửi một câu trả lời (sẽ báo lỗi), chạy `docker compose start mongo`, rồi bấm gửi lại. Hội thoại chỉ có đúng một bản.

Đưa các tin trong `inbound.dead` về xử lý lại:

```powershell
docker compose exec worker /worker replay-dead
```

### Đã thử làm hỏng thật

Chạy ngày 01/01/2027 trên một máy Windows, mỗi dịch vụ một container. Đếm tin trực tiếp trong MongoDB.

| Thử | Kết quả |
|---|---|
| Tắt MongoDB, gửi 50 tin, bật lại | 50 lần `202`; đủ 50 tin, không trùng |
| Tắt PostgreSQL, gửi 50 tin, bật lại | 50 lần `202`; đủ 50 tin, không trùng |
| Giết worker (SIGKILL) lúc đang xử lý 400 tin; thử cả với 1 và 3 worker | Đủ 400 tin, không trùng |
| Tắt worker, gửi 30 tin, khởi động lại RabbitMQ | Đủ 30 tin |
| Gửi khi RabbitMQ đang tắt | `503` sau 3 giây |
| Tắt Redis | Đăng nhập và nhận tin vẫn chạy; bật lại thì client nhận `resync` |
| Gửi 30 lần cùng lúc một `externalId` | Lưu đúng 1 tin |
| Giết `sender` giữa lúc gửi 400 email, 3 lần | Mỗi lần đủ 400 thư, không trùng; thư dở dang chờ tới 60 giây |
| Tắt máy chủ thư, trả lời 5 tin, bật lại | Đủ 5 thư, không trùng |
| Tắt cả hai database, khách nhắn trong khung chat | `202`; tin hiện ra sau khi bật lại |
| Hai khách mở chat với cùng một email | Không ai thấy tin của người kia |
| Khởi động lại API khi đang mở giao diện | Trang tự nối lại và hiện tin đến trong lúc mất kết nối |

Khi không có sự cố, sự kiện tới WebSocket sau khoảng 7 ms (trung vị của 30 lần) tính từ lúc kênh bắt đầu gửi tin, và tin hiện trên màn hình sau khoảng 0,17 giây. Phần lớn là 150 ms trình duyệt cố ý chờ để gộp sự kiện. Đây là số đo trên một máy, chưa phải load test.

Lỗ hổng còn lại, biết trước và chấp nhận:

- **Zalo và Facebook chưa được nối.** Trả lời ở hai kênh này chỉ lưu trong hệ thống, giao diện ghi rõ như vậy.
- Email mới chạy với Mailpit. Chưa thử với nhà cung cấp thư thật, STARTTLS hay đăng nhập SMTP.
- Địa chỉ người gửi email giả mạo được. Khi chạy thật phải để dịch vụ nhận thư kiểm tra SPF, DKIM và DMARC.
- Khung chat chưa hỗ trợ tệp đính kèm. Khách rời trang thì không được báo khi có trả lời.
- Tin phải thử lại có thể được ghi sau tin gửi muộn hơn. Thứ tự hiển thị vẫn đúng vì sắp theo lúc `intake` nhận.
- Ticket bị đóng trong lúc một tin đang chờ thử lại thì tin đó mở ticket mới, mang giờ cũ.
- Chưa có cảnh báo khi `inbound.dead` có tin; phải tự mở trang quản trị RabbitMQ. Tuần 4 làm giám sát.
- RabbitMQ chạy một node: máy chết hẳn thì mất queue. Quorum queue chỉ thật sự có ích khi chạy từ 3 node.
- Ticket bị đóng đúng giữa lúc kiểm tra và lúc ghi thì câu trả lời vẫn được lưu vào ticket đã đóng.
- Đóng rồi mở lại ticket mà chưa có tin mới, sau đó một lần gửi lại đến muộn: ticket chuyển về `pending`.
- Chưa phân quyền, chỉ hiển thị 500 tin mới nhất của mỗi ticket.

## Phát triển và test

```powershell
docker compose up -d postgres mongo rabbitmq redis
```

Backend, chạy trong `backend/` (Go 1.27):

```powershell
go test ./...
```

```powershell
$env:TEST_DATABASE_URL='postgres://support:local-only-postgres-password@localhost:5432/support_inbox?sslmode=disable'; $env:TEST_MONGO_URI='mongodb://localhost:27017'; $env:TEST_RABBITMQ_URL='amqp://support:local-only-rabbitmq-password@localhost:5672/'; $env:TEST_REDIS_URL='redis://localhost:6379/0'; go test -tags integration ./internal/integration
```

Integration test chạy trên PostgreSQL, MongoDB, RabbitMQ và Redis thật. Mỗi test dùng schema, database và tên queue riêng rồi tự xoá, không đụng dữ liệu demo. Thiếu biến môi trường thì test báo lỗi thay vì lặng lẽ bỏ qua.

Frontend, chạy trong `frontend/`, sau `npm ci`:

```powershell
npm run lint; npm run typecheck; npm test; npm run build
```

`npm run dev` mở giao diện phát triển, cần API ở cổng 8080.

CI ([.github/workflows/ci.yml](.github/workflows/ci.yml)) chạy song song: unit test backend, integration test với database và queue thật, kiểm tra frontend, và dựng cả bộ bằng Docker Compose.

## Lộ trình

1. **Luồng chính (xong):** nhận tin, tạo ticket, trả lời trên giao diện.
2. **Bất đồng bộ và real time (xong):** RabbitMQ giữa nhận tin và xử lý, retry, dead-letter, chống trùng; Redis; WebSocket; tách `intake` và `worker`; gửi trả lời qua email và web chat.
3. **AI agent và RAG:** phân loại ticket, soạn nháp trả lời từ tài liệu nội bộ, kèm bộ câu hỏi đánh giá. Nhân viên luôn duyệt trước khi gửi.
4. **Chất lượng:** load test, giám sát, số liệu đo thật trong README.

Kubernetes để sau, khi đã có nhiều service thật sự cần điều phối.
