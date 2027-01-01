# Hàng đợi và real time (tuần 2)

Hợp đồng giữa các tiến trình. Muốn đổi thì sửa ở đây trước.

## Các tiến trình

| Tiến trình | Việc | Phụ thuộc |
|---|---|---|
| `intake` | Nhận tin từ kênh ngoài, kiểm tra, đưa vào queue, trả `202` | RabbitMQ |
| `worker` | Lấy tin từ queue, ghi ticket và tin nhắn | RabbitMQ, PostgreSQL, MongoDB, Redis |
| `api` | API cho nhân viên và WebSocket | PostgreSQL, MongoDB, Redis |
| `sender` | Gửi câu trả lời ra email, xem [channels.md](channels.md) | PostgreSQL, MongoDB, Redis, SMTP |
| `assistant` | Tra tài liệu và soạn nháp bằng AI, xem [ai.md](ai.md) | PostgreSQL, MongoDB, Redis, Gemini, Ollama (tuỳ chọn) |
| `migrate` | Chạy migration và tạo index một lần rồi thoát | PostgreSQL, MongoDB |

`intake` không đụng database, nên database chết thì vẫn nhận được tin. `api` không đụng RabbitMQ. `api` và `worker` còn dùng chung database: đây là hai tiến trình của cùng một miền nghiệp vụ, không phải hai microservice độc lập hoàn toàn.

## Luồng nhận tin

```
kênh ngoài → intake → [inbound.messages] → worker → PostgreSQL, MongoDB → Redis pub/sub → api → WebSocket → trình duyệt
```

`intake` chỉ trả `202` sau khi RabbitMQ xác nhận (publisher confirm) đã lưu tin. Không xác nhận được trong 3 giây thì trả `503`, kênh tự gửi lại.

### Nội dung tin trong queue

JSON, `delivery_mode=2`, `content_type=application/json`, `message_id` = `<channel>:<externalId>`, `correlation_id` = request id của `intake` (worker ghi lại trong log để lần theo một tin).

```json
{
  "version": 1,
  "receivedAt": "2027-01-01T08:00:00.123Z",
  "message": { "externalId": "...", "channel": "web", "customerEmail": "...", "customerName": "...", "subject": "...", "body": "..." }
}
```

`receivedAt` do `intake` đóng dấu (mili giây) và là thời điểm của tin nhắn. Nhờ vậy tin phải thử lại sau mười phút vẫn nằm đúng chỗ trong hội thoại.

## Queue

Tất cả là quorum queue, bền vững. Tên có thể thêm tiền tố để test cách ly.

| Queue | Cấu hình | Vai trò |
|---|---|---|
| `inbound.messages` | dead-letter → `inbound.dead`, `x-delivery-limit` 10 | Queue chính |
| `inbound.retry.1` … `.4` | TTL 5 giây, 30 giây, 2 phút, 10 phút; hết hạn → `inbound.messages` | Chờ thử lại |
| `inbound.dead` | không TTL, `x-delivery-limit` -1 | Chờ người xem xét |

Các queue có dead-letter dùng `x-dead-letter-strategy=at-least-once` và `x-overflow=reject-publish`, để tin không mất trong lúc chuyển queue.

Mỗi mức chờ là một queue riêng vì RabbitMQ chỉ xét hết hạn ở đầu queue: tin chờ 10 phút đứng trước sẽ chặn tin chờ 5 giây đứng sau.

`inbound.dead` tắt giới hạn giao lại vì mặc định của quorum queue là 20 lần: hết lượt mà không có nơi chuyển tiếp thì tin bị xoá.

Cấu hình của queue đã tạo thì không sửa được. Muốn đổi thời gian chờ phải xoá `inbound.retry.*` lúc chúng đang rỗng rồi khởi động lại worker.

## Worker xử lý lỗi

| Tình huống | Hành động |
|---|---|
| Thành công, hoặc tin đã có | `ack` |
| Lỗi tạm thời (database, mạng, hết giờ) | Gửi sang `inbound.retry.N` với header `x-attempt` tăng 1, chờ confirm, rồi `ack` bản gốc |
| Hết 4 lần thử lại | Gửi sang `inbound.dead`, chờ confirm, rồi `ack` |
| JSON hỏng, sai phiên bản, dữ liệu không hợp lệ | Sang thẳng `inbound.dead`: thử lại cũng không khá hơn |
| Không gửi được sang queue khác | `nack` có requeue sau một nhịp nghỉ ngắn |
| Worker chết giữa chừng | RabbitMQ tự giao lại; quá `x-delivery-limit` thì vào `inbound.dead` |

Tin vào `inbound.dead` có header `x-error` (loại lỗi ngắn gọn, không chứa nội dung tin) và `x-failed-at`. Riêng tin bị RabbitMQ tự chuyển do quá `x-delivery-limit` thì không có hai header này, chỉ có `x-death` của RabbitMQ.

Chạy lại: `worker replay-dead` chuyển những tin đang có trong `inbound.dead` về `inbound.messages` với `x-attempt` bằng 0, in số lượng rồi thoát.

**Ít nhất một lần, không phải đúng một lần.** Worker có thể chết sau khi ghi database mà chưa kịp `ack`, nên cùng một tin có thể được xử lý hai lần. Chống trùng nằm ở unique index `(channel, externalId)` của MongoDB và partial unique index của PostgreSQL. Không dùng Redis để chống trùng: key có thể hết hạn hoặc mất, còn index nằm cùng chỗ với dữ liệu.

Mỗi tin có hạn xử lý 10 giây. Mỗi worker xử lý tối đa `WORKER_CONCURRENCY` tin cùng lúc (mặc định 8), prefetch bằng đúng số đó. Khi nhận SIGTERM: ngừng lấy tin mới, làm xong tin đang xử lý, rồi thoát.

## Real time

Sau khi ghi xong, `worker` và `api` gửi lên kênh Redis `tickets.events`:

```json
{ "type": "ticket.changed", "ticketId": 12 }
```

Sự kiện cố ý không chứa nội dung: trình duyệt nhận được thì tải lại phần liên quan qua API, nên quyền truy cập và định dạng chỉ có một nơi quyết định. Worker gửi sự kiện cả khi tin là bản trùng, phòng khi lần trước chết trước lúc gửi.

Redis pub/sub không giữ lại sự kiện. Chấp nhận được vì sự kiện chỉ là lời nhắc; dữ liệu thật nằm ở database, và trình duyệt tải lại khi nối lại cộng với polling thưa. Gửi sự kiện lỗi thì chỉ ghi log, không làm hỏng thao tác đã ghi xong.

### `GET /api/ws`

- Xác thực bằng cookie `session` ngay lúc bắt tay, sai thì `401`. Kiểm tra `Origin` cùng host, vì `SameSite` là lớp bảo vệ duy nhất nếu không có bước này.
- Server chỉ gửi, không nhận. Vừa nối xong gửi `{ "type": "ready" }`.
- Ping mỗi 30 giây. Đóng kết nối khi phiên đăng nhập hết hạn.
- Mỗi kết nối có hàng chờ 16 sự kiện; client chậm làm đầy thì bị ngắt, tự nối lại và tải lại. Một client chậm không được làm chậm các client khác.
- Mất kết nối Redis thì `api` tự nối lại, rồi gửi `{ "type": "resync" }` để client tải lại, vì có thể đã lỡ sự kiện.

Trình duyệt: tải lại dữ liệu khi nhận `ready`, `resync` hoặc `ticket.changed`, sau 150 ms để gộp các sự kiện đến dồn dập. Danh sách và số đếm tải lại tối đa mỗi giây một lần, vì mọi sự kiện đều chạm tới chúng ở mọi trình duyệt; hội thoại đang mở chỉ tải lại theo sự kiện của chính nó nên không cần giới hạn ([số đo](load-test.md)). Mất kết nối thì nối lại sau 1, 2, 4… tối đa 30 giây, cộng ngẫu nhiên 0–1 giây. Đang nối thì polling 60 giây, mất nối thì quay về 5 giây.

## Giới hạn đăng nhập

Redis đếm số lần sai theo `(IP, email)`: quá 5 lần trong 15 phút thì `429 too_many_attempts` kèm `Retry-After`. Đếm theo cặp để kẻ xấu không khoá được tài khoản của người khác. Bộ đếm tăng trước khi kiểm tra mật khẩu, nếu không thì nhiều request gửi cùng lúc đều thấy "chưa quá hạn mức". Đăng nhập đúng thì xoá bộ đếm. Redis chết thì bỏ qua giới hạn và ghi log: thà nới lỏng tạm thời còn hơn không ai đăng nhập được.
