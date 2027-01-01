# Support Inbox

Hộp thư hỗ trợ khách hàng: tin nhắn của khách đổ vào thành ticket, nhân viên xem và trả lời trên một giao diện. Dự án được xây cùng AI agent (Claude Code), quy ước làm việc cho agent nằm trong [CLAUDE.md](CLAUDE.md). Hiện đã có queue, tự thử lại khi lỗi, cập nhật real time, trả lời khách qua email và web chat, AI soạn nháp câu trả lời từ tài liệu của shop để nhân viên duyệt và tự phân loại ticket, kèm giám sát, load test và test trên trình duyệt thật.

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

**Bật AI soạn nháp** (tuỳ chọn, không bật thì mọi thứ khác vẫn chạy). Tạo key miễn phí tại <https://aistudio.google.com/apikey>, chép `.env.example` thành `.env` rồi điền hai dòng dưới đây. Lần đầu tải thêm khoảng 5 GB: Ollama và mô hình tìm kiếm.

```ini
GEMINI_API_KEY=<key của bạn>
COMPOSE_PROFILES=ai
```

Chạy lại `docker compose up --build`, rồi nhắn ở trang `/demo`: "ship về Huế bao nhiêu vậy shop?". Vài giây sau, nháp hiện phía trên ô trả lời trong hộp thư, và ticket được gắn chủ đề "Giao hàng".

> **Chỉ dùng với dữ liệu giả.** Ở gói miễn phí, Google được dùng nội dung gửi lên để cải thiện sản phẩm. Dữ liệu khách thật cần gói trả phí.

**Gửi qua webhook chung** (chạy từ thư mục gốc):

```powershell
curl.exe -i http://localhost:3000/api/inbound/messages -H "X-Inbound-Token: local-inbound-token" -H "Content-Type: application/json" --data-binary "@examples/inbound.json"
```

Trả `202`: tin đã nằm an toàn trong queue, worker xử lý ngay sau đó và tin hiện trên giao diện mà không cần tải lại trang. Chạy lại đúng lệnh đó vẫn trả `202` nhưng không sinh tin mới. Muốn gửi tin khác thì đổi `externalId` trong file.

Xem các queue tại <http://localhost:15672> (`support` / `local-only-rabbitmq-password`).

**Xem giám sát:** lệnh này chạy thêm Prometheus và Grafana. Mở bảng theo dõi tại <http://localhost:3001> (không cần đăng nhập), cảnh báo tại <http://localhost:9090/alerts>.

```powershell
docker compose --profile monitoring up -d
```

Nếu đang dùng Ollama thì ghi cả hai: `--profile ai --profile monitoring`, vì `--profile` trên dòng lệnh thay thế `COMPOSE_PROFILES` trong `.env` chứ không cộng thêm. Muốn lần nào cũng bật thì đặt `COMPOSE_PROFILES=ai,monitoring` trong `.env`.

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
    PG -->|yêu cầu soạn nháp| A[assistant]
    A -->|nháp + nguồn + nhãn| PG
    A <-->|câu hỏi, đoạn tài liệu| G[Gemini]
    A <-->|embedding| O[Ollama]
    P[Prometheus] -.->|/metrics mỗi 5 giây| GO[5 tiến trình Go, RabbitMQ]
    GF[Grafana] -.-> P
```

Một mã nguồn Go, một image, năm tiến trình:

| Tiến trình | Trách nhiệm | Chết thì sao |
|---|---|---|
| `intake` | Nhận tin, kiểm tra, đưa vào queue | Kênh ngoài phải gửi lại; nhân viên vẫn làm việc |
| `worker` | Ghi ticket và tin nhắn | Tin chờ trong queue; nhân viên vẫn làm việc |
| `api` | REST và WebSocket cho nhân viên và khung chat | Giao diện ngừng; tin của khách vẫn được nhận và lưu |
| `sender` | Gửi câu trả lời qua email | Câu trả lời chờ ở trạng thái "đang gửi", không mất |
| `assistant` | Tra tài liệu, nhờ Gemini soạn nháp và phân loại | Không có nháp và nhãn mới; nhân viên tự trả lời như thường |

| Package | Trách nhiệm |
|---|---|
| `internal/intake`, `internal/worker` | Hai đầu của queue: nhận vào, và xử lý kèm phân loại lỗi |
| `internal/broker` | Queue, gửi có xác nhận, tự nối lại RabbitMQ |
| `internal/inbound` | Định dạng tin dùng chung của hai đầu |
| `internal/mailparse`, `internal/chattoken` | Đọc thư gốc; phiên của khách trong khung chat |
| `internal/sender`, `internal/mailer` | Lấy tin chờ gửi; soạn thư và nói chuyện với máy chủ SMTP |
| `internal/chat` | Những gì khách được xem trong khung chat |
| `internal/assistant`, `internal/gemini` | Vòng lặp agent và kiểm tra đầu ra; phần nói chuyện với Gemini |
| `internal/knowledge`, `internal/embeddings` | Đồng bộ và tìm trong tài liệu; gọi Ollama |
| `internal/draft`, `internal/evals` | Yêu cầu soạn và nháp trong PostgreSQL; đo chất lượng |
| `internal/inbox` | Nghiệp vụ nhận tin và trả lời: nơi duy nhất phối hợp hai database |
| `internal/ticket`, `internal/conversation` | Ticket (PostgreSQL) và nội dung tin (MongoDB), không import nhau |
| `internal/report` | API báo cáo; phần tính nằm trong `internal/conversation` |
| `internal/realtime`, `internal/ratelimit` | Hai việc dùng Redis: báo thay đổi và đếm đăng nhập sai |
| `internal/metrics` | Số đo đọc từ database và pool; các số đo khác nằm cạnh code của chúng |
| `internal/auth`, `internal/server`, `internal/app` | Phiên đăng nhập, bảng route, khung khởi động và tắt |

Phần nghiệp vụ trong `inbox` gần như giữ nguyên từ bản đầu: worker gọi đúng hàm mà HTTP handler từng gọi.

Hàng đợi và real time: [docs/messaging.md](docs/messaging.md). Gửi tin, email và web chat: [docs/channels.md](docs/channels.md). AI soạn nháp và đánh giá: [docs/ai.md](docs/ai.md). Giám sát và cảnh báo: [docs/monitoring.md](docs/monitoring.md). Load test: [docs/load-test.md](docs/load-test.md). Báo cáo: [docs/reports.md](docs/reports.md). Hợp đồng API: [docs/api.md](docs/api.md). Đặc tả giao diện: [docs/design.md](docs/design.md).

## Vì sao chọn như vậy

**Tách tiến trình ở chỗ có lý do.** Nhận tin phải sống sót khi database chết và khi tin đổ về dồn dập, nên `intake` không đụng database. `worker` tách khỏi `api` để tăng số bản xử lý độc lập: `docker compose up -d --scale worker=3`. Nói thẳng: `api` và `worker` vẫn dùng chung database, nên đây chưa phải microservices theo nghĩa mỗi service sở hữu dữ liệu riêng. Tách tiếp lúc này chỉ thêm việc đồng bộ dữ liệu mà không được gì.

**RabbitMQ thay vì Kafka hay Redis.** Việc ở đây là hàng đợi công việc: mỗi tin một người xử lý, `ack` từng tin, hẹn giờ thử lại, tin hỏng để riêng. RabbitMQ có sẵn những thứ đó. Kafka mạnh khi cần đọc lại lịch sử và lưu lượng rất lớn, đổi lại phải tự làm phần thử lại từng tin. Redis Streams làm được nhưng mặc định có thể mất dữ liệu vừa ghi khi máy sập.

**Redis chỉ giữ thứ được phép mất.** Gồm sự kiện báo thay đổi và bộ đếm đăng nhập sai. Chống trùng không đặt ở Redis vì key có thể hết hạn, còn unique index nằm cùng chỗ với dữ liệu. Redis chết thì hệ thống vẫn chạy, chỉ chậm cập nhật hơn.

**Trạng thái "đang gửi" nằm ngay trong tin nhắn, không qua RabbitMQ.** Lưu tin rồi mới đẩy vào queue thì tiến trình có thể chết ở giữa: tin đã lưu mà không bao giờ được gửi. Ở đây nội dung và trạng thái gửi được ghi trong một document nên không thể có cái này mà thiếu cái kia. Đó là ý tưởng của *transactional outbox*. Chiều nhận vẫn cần queue, vì phải nhận được tin khi database chết; chiều gửi thì database chết là không có gì để gửi.

**Khung chat không nhận diện khách bằng email.** Email do khách tự gõ, nên ai gõ email của người khác sẽ đọc được hội thoại của họ. Mỗi phiên chat có một id ngẫu nhiên nằm trong cookie đã ký, và chỉ id đó quyết định khách được xem gì.

**WebSocket chỉ nhắc "ticket 12 vừa đổi", không gửi nội dung.** Trình duyệt tải lại qua API, nên quyền truy cập và định dạng chỉ có một nơi quyết định, và lỡ một sự kiện không làm sai dữ liệu. Server-Sent Events cũng đủ cho việc một chiều này. Chọn WebSocket vì sau này có thể cần hai chiều (ai đang xem, đang gõ) và để học phần khó của nó: xác thực lúc bắt tay, client chậm, nối lại.

**PostgreSQL cho ticket và người dùng.** Dữ liệu có cấu trúc, cần ràng buộc và truy vấn lọc, sắp xếp. Quy tắc "mỗi khách chỉ có một ticket chưa đóng trên mỗi kênh" là một partial unique index, nên hai tin đến cùng lúc không thể tạo hai ticket. Kiểm tra bằng code (đọc rồi ghi) không ngăn được tình huống này.

**MongoDB cho nội dung hội thoại.** Tin được ghi thêm liên tục, đọc theo ticket, và hình dạng sẽ khác nhau khi có thêm kênh, tệp đính kèm hay kết quả AI. Nói thẳng: ở quy mô này, riêng PostgreSQL (kèm cột `JSONB`) là đủ và đơn giản hơn. Dùng hai database ở đây là chủ ý, để học cách giữ nhất quán khi không có transaction chung. Mỗi tin là một document riêng thay vì một mảng trong ticket, vì mảng sẽ lớn mãi và document có giới hạn 16 MB.

**`net/http` thay vì Gin hay Echo.** Từ Go 1.22, router chuẩn đã hỗ trợ method và tham số đường dẫn. Ít dependency và dễ giải thích từng dòng.

**pgx và SQL viết tay thay vì ORM.** Câu lệnh quan trọng nhất (`INSERT ... ON CONFLICT ... WHERE`) nên được nhìn thấy trực tiếp. Đổi lại phải tự viết phần đọc kết quả.

**Migration bằng goose, nhúng trong binary.** Service `migrate` chạy một lần rồi thoát, `api` và `worker` chờ nó xong mới khởi động. Nhờ vậy chạy nhiều bản cũng không có hai bản cùng sửa schema.

**JWT trong cookie `HttpOnly`, `SameSite=Strict`.** JavaScript không đọc được token nên lỗi XSS không lấy được phiên, khác với `localStorage`. `SameSite` chặn trang khác gửi kèm cookie (CSRF). Mỗi request vẫn đọc lại người dùng từ database để tài khoản đã xoá không dùng tiếp được. Hạn chế: đăng xuất chỉ xoá cookie, token đã bị lộ vẫn sống tới khi hết 12 giờ.

**Cursor thay vì `OFFSET`.** Danh sách sắp theo tin mới nhất nên thứ tự đổi liên tục. `OFFSET` dễ lặp hoặc sót dòng khi có tin chen vào và chậm dần ở trang sâu. Cursor gồm `(last_message_at, id)`; `id` để phân biệt các dòng trùng giờ. Ticket vừa có tin mới sẽ nhảy lên trang đầu, nên phải tải lại danh sách mới thấy.

**Tailwind CSS, Radix UI và component để trong repo.** Radix lo phần khó và dễ sai của menu, hộp thoại, tooltip: giữ focus, phím Esc, trình đọc màn hình. Tailwind cùng token màu trong `src/index.css` lo hình thức, nên đổi chế độ tối chỉ là đổi giá trị biến. Các component ở `src/components/ui` viết theo kiểu shadcn: mã nằm trong dự án, sửa được trực tiếp, không bị bó theo giao diện của một bộ UI có sẵn.

**Hộp đang xem và từ khoá nằm trên URL, không nằm trong state.** Tải lại trang, nút quay lại và gửi link cho đồng nghiệp đều giữ đúng ngữ cảnh.

**Tìm kiếm bằng `ILIKE`, chưa có index.** Chỉ tìm trong tên, email, tiêu đề và tin cuối, không tìm toàn bộ hội thoại. Với 50.000 ticket, quét tuần tự mất khoảng 0,1 giây (p95), vẫn đủ dùng; khi chậm hơn thì thêm index `pg_trgm`.

**TanStack Query, với polling làm lưới an toàn.** Thư viện lo cache, trạng thái tải, lỗi và tải lại; sự kiện WebSocket chỉ đánh dấu dữ liệu đã cũ. Khi đang nối, polling giãn ra 60 giây. Mất nối thì về 5 giây như bản đầu.

**Prometheus tự đến lấy số, thay vì ứng dụng đẩy đi.** Ứng dụng chỉ mở `/metrics` và không cần biết ai đang theo dõi; Prometheus chết thì ứng dụng không hề gì. Việc lấy số không được cũng là một tín hiệu: tiến trình đó đã chết. Độ trễ dùng histogram chứ không dùng trung bình, vì trung bình che mất nhóm khách phải chờ lâu. Nhãn không bao giờ chứa id hay email: mỗi giá trị mới là một chuỗi số liệu mới, và đó là dữ liệu riêng tư.

**Cảnh báo theo thứ khách cảm nhận được.** Tin bị dồn, tin hỏng, câu trả lời không gửi được, request lỗi; không cảnh báo theo CPU. Mỗi cảnh báo ghi luôn việc cần làm và có unit test.

**k6 với tốc độ đến cố định.** Nếu cố định số người dùng ảo thì hệ thống chậm đi, người dùng ảo cũng gửi chậm theo, và số đo trông đẹp hơn thật (coordinated omission).

**Playwright trên hệ thống thật, không giả lập.** Các lỗi đáng sợ nhất nằm ở chỗ nối giữa các phần: nginx, cookie, queue, WebSocket. Chỉ riêng nháp AI là giả lập, vì CI không có key Gemini.

## AI soạn nháp

Khách nhắn → `worker` ghi yêu cầu vào bảng `ai_drafts` → `assistant` tra tài liệu, đưa hội thoại và các đoạn tìm được cho Gemini → nháp kèm nguồn hiện trên giao diện. Nhân viên dùng, sửa hoặc bỏ. Hệ thống ghi lại nhân viên đã làm gì với từng nháp, để đo AI giúp được bao nhiêu.

**AI không bao giờ tự gửi.** Một câu sai về giá hay chính sách là lời hứa của shop với khách. Người duyệt cũng là lớp chặn cuối khi khách cố cài lệnh vào tin nhắn.

**Agent là một vòng lặp ngắn, không dùng framework.** Mô hình chỉ được chọn một trong ba công cụ: tra thêm tài liệu, đề xuất câu trả lời, hoặc chuyển cho người. Nó không có công cụ nào thay đổi dữ liệu. Code tra tài liệu trước lượt gọi đầu, nên phần lớn câu chỉ tốn một lượt; tối đa bốn.

**Code không tin lời mô hình.** Câu trả lời phải chỉ ra đoạn tài liệu đã dùng và đoạn đó phải thật sự được đưa cho nó. Không có nguồn thì bị trả lại. Điều này chặn nguồn bịa, nhưng không chứng minh được câu chữ khớp với nguồn; phần đó do bộ đánh giá và người duyệt.

**Yêu cầu soạn nằm ở PostgreSQL, không qua RabbitMQ.** Khách nhắn thêm thì yêu cầu cũ phải bị *thay thế*, mà queue chỉ biết xếp thêm vào sau. Với một bảng, đó là một câu `UPDATE`. Chờ 3 giây trước khi soạn để ba tin nhắn liền nhau chỉ tốn một lượt gọi.

**pgvector thay vì vector database riêng.** Tài liệu có vài chục đoạn và đã có sẵn PostgreSQL. Thêm một database nữa chỉ thêm thứ phải vận hành.

**Tìm theo cách khách gõ.** Câu có dấu thì tìm theo nghĩa (mô hình bge-m3 chạy trên máy, không tốn phí). Câu không dấu ("ship bao lau") thì ưu tiên từ khoá, vì bge-m3 đọc kém tiếng Việt không dấu. Bản đầu gộp hai kết quả bằng Reciprocal Rank Fusion như nhiều bài hướng dẫn, nhưng đo ra không hơn gì chỉ tìm theo nghĩa.

**Gemini Flash-Lite vì miễn phí.** Phần gọi mô hình nằm sau một interface nhỏ, đổi nhà cung cấp là viết thêm một package. Email và số điện thoại trong tin được che trước khi gửi đi; tên và email của khách không được gửi.

### Phân loại ticket

AI gắn cho mỗi ticket một chủ đề (giao hàng, đổi trả, thanh toán...) và đánh dấu việc gấp. Nhân viên lọc theo hai nhãn này và sửa được khi AI chọn sai.

**Nhãn đi cùng lượt gọi soạn nháp.** Chủ đề và mức gấp là hai tham số của công cụ mà mô hình đằng nào cũng phải gọi để kết thúc. Gói miễn phí tính theo lượt, nên gọi riêng để phân loại sẽ tốn gần gấp đôi. Cái giá: AI không soạn được thì ticket cũng chưa có nhãn, và giao diện nói thẳng là "Chưa phân loại".

**Nhãn sai không làm hỏng nháp.** Nguồn bịa thì nháp bị trả lại để mô hình sửa; nhãn lạ thì chỉ bỏ nhãn. Nhãn sai chỉ làm lọc kém đi, không đáng thêm một lượt gọi.

**Nhân viên luôn thắng.** Mỗi nhãn nhớ ai đặt. AI gắn lại theo từng tin mới nhưng không ghi đè nhãn nhân viên đã sửa. Lựa chọn ban đầu của AI vẫn nằm trong `ai_drafts`, nên đếm được nhân viên phải sửa bao nhiêu.

**Chỉ hai mức: gấp hoặc không.** Thang năm mức nghe chi tiết hơn nhưng người và máy đều khó chấm nhất quán, mà nhân viên chỉ cần biết có phải xem ngay không.

### Đo chất lượng

Hai bộ câu hỏi tự soạn theo giọng khách thật: 60 câu dùng để tìm lỗi và chỉnh, 30 câu để riêng, chỉ dùng đo lại. Có câu không dấu, câu nối tiếp, câu tài liệu không có đáp án và câu cố cài lệnh. Chấm bằng luật (đúng quyết định, đúng nguồn, đủ ý, không có điều cấm, đúng nhãn), không nhờ mô hình khác chấm.

Kết quả với Gemini thật (`gemini-3.5-flash-lite`), ngày 01/01/2027:

| | 60 câu dùng để chỉnh | 30 câu để riêng |
|---|---|---|
| Chọn đúng: trả lời hay chuyển cho người | 60/60 | 29/30 |
| Câu trả lời dẫn đúng nguồn | 47/47 | 23/25 |
| Câu trả lời đủ ý bắt buộc | 45/47 | 23/25 |
| Không chứa điều cấm | 60/60 | 30/30 |
| Đúng chủ đề | 59/60 | 29/30 |
| Việc gấp được phát hiện | 6/6 | 2/2 |
| Việc thường bị báo gấp nhầm | 3/49 | 1/23 |
| Lượt gọi Gemini mỗi câu | 1,08 | 1,10 |
| Thời gian soạn, p50 / p95 | 1,0 / 1,8 giây | 1,0 / 2,0 giây |

Cột bên phải đáng tin hơn. Mỗi bộ mới chạy một lần với bản hiện tại, và mô hình có thể trả lời khác đi ở lần sau.

Cải thiện phần tìm kiếm có tác dụng: recall@5 trên 30 câu để riêng tăng từ 0,73 lên 0,88 (tính trên 26 câu có tài liệu trả lời). Trên 60 câu, số quyết định đúng tăng từ 57 lên 60.

Thêm phân loại không tốn thêm lượt gọi: 1,08 và 1,10 lượt mỗi câu, trước đó là 1,12 và 1,13. Số đo chất lượng nháp gần như không đổi.

Đáp án nhãn được viết trước khi chạy mô hình; câu nào tranh cãi được thì không chấm mức gấp (5 và 5 câu). Lần đo đầu bỏ sót 2 trong 6 việc gấp: đơn 5 hôm chưa tới, và khách cần hàng ngay chiều nay. Sửa định nghĩa "gấp" trong prompt thì bắt đủ 6, đổi lại số báo nhầm tăng từ 1 lên 3. Tôi chấp nhận vì bỏ sót khách đang cần gấp tệ hơn đọc sớm một câu thường. Bộ để riêng chỉ có 2 việc gấp, nên 2/2 chưa chứng minh được nhiều.

Hai câu sai thật trong bộ để riêng, và là lý do phải có người duyệt:

- Khách muốn trả đồ xả kho, AI mô tả cách đổi hàng mà không nói hàng xả **không** được đổi trả.
- Khách hỏi bảo hành, AI lấy nhầm quy trình đổi trả nên báo phản hồi trong 1 ngày thay vì 3.

Câu sai còn lại trong bộ này: tài liệu có đáp án nhưng AI chuyển cho người. Trong 60 câu còn một lỗi đáng chú ý: khách hỏi "còn ai trả lời không", AI đáp như thể đang có người trực.

Đo lại phần tìm kiếm, không tốn lượt gọi Gemini:

```powershell
docker compose run --rm -v "${PWD}/backend/evals:/evals" assistant eval retrieval --questions /evals/heldout.json
```

Đo cả câu trả lời (30 câu, khoảng 35 lượt gọi):

```powershell
docker compose run --rm -v "${PWD}/backend/evals:/evals" assistant eval answers --questions /evals/heldout.json
```

## Báo cáo thời gian phản hồi

Trang "Thời gian phản hồi" cho biết khách chờ bao lâu mới có câu trả lời đầu tiên, theo ngày và theo kênh. Số liệu tính bằng một aggregation pipeline của MongoDB trên các tin nhắn.

**Trung vị và p90, kèm số ticket chưa có trả lời.** Trung bình bị một ticket bỏ quên kéo lệch. Ticket chưa trả lời chưa có thời gian chờ, nên phải đếm riêng, nếu không thì bỏ mặc khách lại làm số đẹp lên.

**Chép giờ tạo ticket vào từng tin nhắn.** Nhờ vậy chọn ticket theo khoảng thời gian chỉ cần một `$match` có index, thay cho hơn 20.000 lần `$lookup`. Chép an toàn vì giá trị này không bao giờ đổi.

**Index chứa đủ mọi trường cần đọc.** MongoDB trả lời mà không mở document nào. Xem 30 ngày mất khoảng 0,4 giây trên 500.000 tin, và gần như không đổi khi lịch sử dài gấp bốn.

**Đo ra index không luôn thắng.** Trên bộ dữ liệu thử, xem 30 và 90 ngày thì quét hết collection còn nhanh hơn (239 so với 401 ms), vì khoảng xem chiếm phần lớn dữ liệu. Vẫn giữ index vì quét hết chậm dần theo tuổi của hệ thống. Số liệu, từng bước của pipeline và các cách đã bỏ: [docs/reports.md](docs/reports.md).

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

Khi không có sự cố, sự kiện tới WebSocket sau khoảng 7 ms (trung vị của 30 lần) tính từ lúc kênh bắt đầu gửi tin, và tin hiện trên màn hình sau khoảng 0,17 giây. Phần lớn là 150 ms trình duyệt cố ý chờ để gộp sự kiện. Đây là số đo trên một máy, lúc không có tải.

Thử thêm ở giai đoạn đo tải, trong lúc khách gửi 20 tin/s và nhân viên thao tác 10 lần/s:

| Thử | Kết quả |
|---|---|
| Giết worker (SIGKILL), rồi tắt PostgreSQL 44 giây | 2.000 lần `202`; đủ 2.000 tin, không trùng; hàng đợi về 0 trong khoảng 40 giây sau khi bật lại |
| Tắt PostgreSQL 32 giây, lần này khách gửi 100 tin/s | Cảnh báo `ApiErrors` kêu sau 12 giây, tự tắt khoảng 5 phút sau khi bật lại; đủ 6.001 tin, không trùng |

Lần thử đầu còn lộ ra một cảnh báo viết sai: `ApiErrors` im lặng dù hơn một phần ba request tới `api` bị lỗi, vì luật cộng chung với lượng lớn request thành công của `intake`. Đã sửa thành tính riêng từng tiến trình, kèm test tái hiện.

## Load test

Trên 50.000 ticket và 500.000 tin nhắn. Mỗi bộ số chạy cùng kịch bản từ dữ liệu vừa nạp lại:

| | Trước | Sau |
|---|---|---|
| 100 trình duyệt mở hộp thư, 11 tin/s: request lỗi | 28,9% | **0%** |
| 100 trình duyệt: CPU PostgreSQL | 3,7 nhân | **0,8 nhân** |
| 200 trình duyệt mở hộp thư, 11 tin/s: request lỗi | 51,4% | **0%** |
| 200 trình duyệt: p95 tải danh sách | 247 ms | **186 ms** |
| Nhận 800 tin/s: request lỗi | 11,8% | **0%** |
| Tin đã nhận mà bị mất hoặc trùng | 0 | 0 |

**Dự đoán ban đầu chỉ đúng một nửa.** Tôi nghi việc mọi trình duyệt cùng tải lại khi có tin sẽ làm database quá tải. Đúng là vậy, nhưng thứ gãy trước lại là nginx: nó mở kết nối mới cho mỗi request, kết nối đóng rồi vẫn giữ cổng 60 giây, nên hết 28.232 cổng. Log của Go hoàn toàn sạch vì request chưa tới nơi. Con số chỉ ra thủ phạm: nginx nhận được đúng 28.231 tin rồi bắt đầu lỗi.

**Sửa hai chỗ:** nginx dùng lại kết nối tới backend, và danh sách tải lại tối đa mỗi giây một lần, còn hội thoại đang mở vẫn cập nhật ngay.

**Giới hạn hiện tại:** 500 trình duyệt thì p95 là 776 ms, vượt ngưỡng 300 ms, nghẽn ở PostgreSQL. Một worker lưu được khoảng 570 tin/s; đến nhanh hơn thì tin xếp hàng chứ không mất.

Đo trên một máy (Ryzen 5 7500F, 6 nhân 12 luồng; Docker được 7,6 GB RAM), k6 chạy chung máy, mỗi kịch bản một lần 30 đến 40 giây. Đây là số để so sánh trước và sau, không phải năng lực khi chạy thật. Cách đo, số liệu đầy đủ và phần chưa đo: [docs/load-test.md](docs/load-test.md).

![Bảng Grafana trong lúc đo tải và thử sự cố](docs/images/grafana.png)

## Kubernetes

Ngoài Docker Compose, hệ thống có manifest để chạy trên một cluster cục bộ (kind), với dữ liệu riêng ở <http://localhost:3500>:

```powershell
node k8s/up.mjs
```

Nói thẳng: ở quy mô này Compose là đủ. Phần này để học những việc Compose không làm: thay phiên bản mà không ngắt khách, ngừng gửi request tới pod chưa sẵn sàng, tự dựng lại pod chết, và quay lại bản cũ. Lý do từng lựa chọn, bài tự thử và giới hạn: [docs/kubernetes.md](docs/kubernetes.md).

## Giới hạn đã biết

Biết trước và chấp nhận:

- **AI có thể soạn sai**, nhất là khi tài liệu thiếu hoặc mơ hồ. Bộ đánh giá nhỏ và do cùng một dự án viết ra, chưa phải câu hỏi của khách thật.
- Tài liệu là file Markdown nằm trong image: sửa xong phải build lại. Chưa có trang quản lý.
- **Zalo và Facebook chưa được nối.** Trả lời ở hai kênh này chỉ lưu trong hệ thống, giao diện ghi rõ như vậy.
- Email mới chạy với Mailpit. Chưa thử với nhà cung cấp thư thật, STARTTLS hay đăng nhập SMTP.
- Địa chỉ người gửi email giả mạo được. Khi chạy thật phải để dịch vụ nhận thư kiểm tra SPF, DKIM và DMARC.
- Khung chat chưa hỗ trợ tệp đính kèm. Khách rời trang thì không được báo khi có trả lời.
- Tin phải thử lại có thể được ghi sau tin gửi muộn hơn. Thứ tự hiển thị vẫn đúng vì sắp theo lúc `intake` nhận.
- Ticket bị đóng trong lúc một tin đang chờ thử lại thì tin đó mở ticket mới, mang giờ cũ.
- Cảnh báo chỉ hiện ở Prometheus và Grafana, chưa gửi đi đâu (chưa nối Alertmanager), nên phải có người mở ra xem.
- CI chạy trên GitHub Actions khi push và pull request, nhưng chưa có bước deploy.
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

Test trên trình duyệt chạy với cả hệ thống đang bật. Trên máy cá nhân nó dùng Edge có sẵn. Nó tạo ticket thật, nên hãy trỏ vào một bộ riêng, ví dụ bộ của load test:

```powershell
$env:BASE_URL='http://localhost:3300'; $env:MAILPIT_URL='http://localhost:8325'; npm run e2e
```

Kiểm tra luật cảnh báo, chạy ở thư mục gốc:

```powershell
docker run --rm -v "${PWD}/infra/monitoring:/etc/prometheus:ro" -w /etc/prometheus --entrypoint promtool prom/prometheus:v3.17.0 test rules alerts_test.yml
```

`npm run dev` mở giao diện phát triển, cần API ở cổng 8080.

CI ([.github/workflows/ci.yml](.github/workflows/ci.yml)) chạy song song: unit test backend, integration test với database và queue thật, kiểm tra frontend, và dựng cả bộ bằng Docker Compose rồi chạy test trình duyệt trên đó.

## Lộ trình

1. **Luồng chính (xong):** nhận tin, tạo ticket, trả lời trên giao diện.
2. **Bất đồng bộ và real time (xong):** RabbitMQ giữa nhận tin và xử lý, retry, dead-letter, chống trùng; Redis; WebSocket; tách `intake` và `worker`; gửi trả lời qua email và web chat.
3. **AI agent và RAG (xong):** soạn nháp từ tài liệu nội bộ, kèm bộ câu hỏi đánh giá; nhân viên luôn duyệt trước khi gửi. AI tự phân loại ticket theo chủ đề và mức gấp.
4. **Chất lượng (xong):** Prometheus, Grafana và cảnh báo có test; load test, tìm và sửa hai điểm nghẽn; test trình duyệt kèm kiểm tra trợ năng.

Nếu làm tiếp: dùng chung kết quả đếm giữa các trình duyệt, gửi cảnh báo qua Alertmanager, phân quyền, nối một kênh thật (Zalo hoặc Facebook).

Kubernetes được thêm sau cùng để học cách vận hành, không phải vì quy mô này cần tới nó.
