# Hợp đồng API

Backend và frontend đều bám theo file này. Muốn đổi API thì sửa ở đây trước.

## Quy ước chung

- Tiền tố `/api`, JSON UTF-8, tên trường `camelCase`, thời gian RFC 3339 UTC.
- Body tối đa 64 KiB. Trường lạ trong body bị từ chối (`invalid_request`).
- Lỗi luôn có dạng:

```json
{ "error": { "code": "invalid_request", "message": "Mô tả cho người đọc", "fields": { "body": "không được để trống" } } }
```

`fields` chỉ xuất hiện khi lỗi gắn với trường cụ thể.

| HTTP | `code` | Khi nào |
|---|---|---|
| 400 | `invalid_request` | JSON hỏng, thiếu hoặc sai trường, query sai |
| 401 | `unauthorized` | Chưa đăng nhập, phiên hết hạn, sai token webhook |
| 401 | `invalid_credentials` | Sai email hoặc mật khẩu (không nói rõ cái nào) |
| 404 | `not_found` | Không có ticket |
| 409 | `ticket_closed` | Trả lời ticket đã đóng |
| 409 | `open_ticket_exists` | Mở lại ticket khi khách đã có ticket khác chưa đóng trên cùng kênh |
| 409 | `ticket_not_open` | Yêu cầu soạn nháp cho ticket không ở trạng thái `open` |
| 409 | `not_retryable` | Gửi lại một tin không ở trạng thái gửi lỗi |
| 413 | `payload_too_large` | Body quá 64 KiB |
| 429 | `too_many_attempts` | Đăng nhập sai quá nhiều lần; kèm header `Retry-After` (giây) |
| 429 | `too_many_requests` | Khung chat gửi quá nhanh (nginx trả) |
| 503 | `unavailable` | `intake` chưa đưa được tin vào queue, gửi lại cùng `externalId` là an toàn; hoặc `/readyz` khi một phụ thuộc chưa sẵn sàng |
| 500 | `internal` | Lỗi khác; chi tiết chỉ nằm trong log |

## Xác thực

- Nhân viên: JWT HS256 trong cookie `session` (`HttpOnly`, `SameSite=Strict`, `Path=/`, 12 giờ, `Secure` theo cấu hình). JavaScript không đọc được token.
- Khách trong khung chat: cookie `chat_session`, xem [channels.md](channels.md).
- Kênh gửi tin vào: header `X-Inbound-Token`, so sánh constant-time.

## Kiểu dữ liệu

```ts
type User = { id: number; email: string; name: string };

type TicketStatus = "open" | "pending" | "closed";
// open: chờ nhân viên; pending: đã trả lời, chờ khách; closed: đã xong

type Topic = "shipping" | "returns" | "warranty" | "payment" | "product" | "custom_order" | "account" | "other";

type Ticket = {
  id: number;
  channel: string;
  customerEmail: string;
  customerName: string;
  subject: string;
  status: TicketStatus;
  lastMessagePreview: string; // tối đa 140 ký tự (rune)
  lastMessageAt: string;
  createdAt: string;
  topic: Topic | null;                // null: chưa phân loại
  topicBy: "ai" | "agent" | null;     // ai đặt topic; null khi topic là null
  urgent: boolean;                    // false khi chưa ai đánh giá
  urgentBy: "ai" | "agent" | null;    // null: chưa ai đánh giá
};

type Message = {
  id: string;
  ticketId: number;
  direction: "inbound" | "outbound";
  authorName: string;
  body: string;
  createdAt: string;
  delivery?: { status: "pending" | "sent" | "failed" | "unsupported"; error?: "rejected" | "unreachable" }; // chỉ tin outbound
};
```

Ý nghĩa của `delivery`: [channels.md](channels.md). Ý nghĩa từng `topic` và `urgent`: [ai.md](ai.md#phân-loại-ticket).

## Endpoint

### `POST /api/auth/login`
Body `{ "email", "password" }` → `200 { "user": User }` và đặt cookie.

### `POST /api/auth/logout`
→ `204`, xoá cookie. Gọi khi chưa đăng nhập vẫn `204`.

### `GET /api/auth/me`
→ `200 { "user": User }` hoặc `401`.

### `POST /api/inbound/messages` (header `X-Inbound-Token`)

```json
{
  "externalId": "msg-001",
  "channel": "web",
  "customerEmail": "khach@example.com",
  "customerName": "Khách A",
  "subject": "Không đăng nhập được",
  "body": "Tôi quên mật khẩu"
}
```

- Bắt buộc mọi trường trừ `subject` (mặc định `"(không có tiêu đề)"`).
- `customerRef` tuỳ chọn: id của khách trên kênh đó, mặc định bằng `customerEmail`.
- Giới hạn theo rune: `externalId` 200, `customerRef` 200, `channel` 32 (`[a-z0-9_-]+`), `customerEmail` 254, `customerName` 120, `subject` 200, `body` 10000. Email được trim và chuyển chữ thường; `body` chỉ toàn khoảng trắng là không hợp lệ.
- Khách đang có ticket chưa đóng trên cùng kênh: tin được thêm vào ticket đó và ticket về `open`. Nếu không: tạo ticket mới.
- `202 { "status": "accepted" }`: tin đã nằm an toàn trong queue, ticket sẽ xuất hiện sau đó. Không có `ticketId` vì lúc này ticket chưa được tạo.
- `503 unavailable`: chưa nhận được, hãy gửi lại.
- Gửi lại cùng `(channel, externalId)` vẫn `202`; `worker` bỏ qua bản trùng, không đổi dữ liệu.
- Do tiến trình `intake` phục vụ. Xem [messaging.md](messaging.md).

### `GET /api/tickets?status=open&topic=...&urgent=true&q=...&customerEmail=...&limit=20&cursor=...`
- `status` tuỳ chọn; `limit` 1–100, mặc định 20; `cursor` là chuỗi mờ lấy từ trang trước.
- `topic` tuỳ chọn: một `Topic`, hoặc `none` cho ticket chưa phân loại. Giá trị khác: `400`.
- `urgent` tuỳ chọn: `true` hoặc `false`. Giá trị khác: `400`.
- `q` tuỳ chọn, trim, tối đa 100 rune: tìm không phân biệt hoa thường trong tên khách, email, tiêu đề và `lastMessagePreview`. `%` và `_` được hiểu là ký tự thường. Không tìm trong toàn bộ nội dung hội thoại.
- `customerEmail` tuỳ chọn: khớp chính xác sau khi trim và chuyển chữ thường; dùng để xem các ticket khác của một khách.
- Các điều kiện kết hợp bằng AND. Giá trị rỗng coi như không lọc.
- Sắp theo `lastMessageAt` giảm dần, rồi `id` giảm dần.
- `200 { "tickets": Ticket[], "nextCursor": string | null }`.

### `GET /api/tickets/counts`
→ `200 { "counts": { "open": 3, "pending": 1, "closed": 12 } }`. Luôn có đủ ba khoá, kể cả khi bằng 0.

### `GET /api/tickets/{id}`
→ `200 { "ticket": Ticket }`.

### `PATCH /api/tickets/{id}`
Body `{ "status": "open" | "closed" }` → `200 { "ticket": Ticket }`.
- `pending` chỉ do hệ thống đặt khi trả lời, gửi lên bị `400`.
- Mở lại ticket khi khách đã có ticket khác chưa đóng trên cùng kênh: `409` với code `open_ticket_exists`.

### `PATCH /api/tickets/{id}/labels`
Nhân viên sửa nhãn. Body `{ "topic"?: Topic, "urgent"?: boolean }`, ít nhất một trường → `200 { "ticket": Ticket }`.
- Trường được gửi thành của nhân viên (`topicBy`/`urgentBy` = `agent`), kể cả khi giá trị không đổi: đó là xác nhận, và AI không ghi đè nữa. Trường không gửi giữ nguyên.
- Sửa được ở mọi trạng thái ticket. Không đổi `status` hay thứ tự trong danh sách.
- Không có trường nào, `topic` lạ hoặc `null`: `400`.
- Gửi sự kiện `ticket.changed`.

### `GET /api/tickets/{id}/messages`
→ `200 { "messages": Message[] }`, cũ trước mới sau, tối đa 500 tin mới nhất.

### `POST /api/tickets/{id}/messages`
Body `{ "clientMessageId": "<uuid>", "body": "..." }` → `201 { "message": Message }`, ticket chuyển `pending`.
- `body` tối đa 10000 rune, không được toàn khoảng trắng.
- Gửi lại cùng `clientMessageId` cho cùng ticket: `200` với đúng tin đã lưu.

### `POST /api/tickets/{id}/messages/{messageId}/retry`
Gửi lại tin `failed`, xem [channels.md](channels.md).

### Nháp của AI
`GET|POST|DELETE /api/tickets/{id}/draft`, và trường `draftId` tuỳ chọn khi trả lời: xem [ai.md](ai.md).

### Email vào và web chat
`POST /api/inbound/email`, `POST|DELETE /api/inbound/chat/session`, `POST /api/inbound/chat/messages`, `GET /api/chat/messages`, `GET /api/chat/ws`: xem [channels.md](channels.md).

### `GET /api/reports/first-response?days=30&channel=...`
- `days` từ 1 đến 90, mặc định 30: số ngày tính tới hôm nay, theo giờ Việt Nam. `channel` tuỳ chọn, cùng định dạng với `channel` của tin vào. Sai: `400`.

```ts
type Stats = { tickets: number; answered: number; medianSeconds: number | null; p90Seconds: number | null };
// thời gian là null khi chưa ticket nào có trả lời

type Report = {
  total: Stats;
  days: (Stats & { date: string })[];       // "2027-01-31", cũ trước mới sau, đủ mọi ngày
  channels: (Stats & { channel: string })[]; // nhiều ticket trước
};
```

→ `200 { "report": Report }`. `channel` chỉ lọc `total` và `days`; `channels` luôn có đủ mọi kênh để so sánh. Cách tính: [reports.md](reports.md).

### `GET /api/ws`
WebSocket báo thay đổi, xem [messaging.md](messaging.md).

### `GET /healthz`, `GET /readyz` (không có tiền tố `/api`)
`healthz`: tiến trình còn sống → `200`. `readyz` → `200` khi phụ thuộc bắt buộc đều sẵn sàng, ngược lại `503`: `api` cần PostgreSQL và MongoDB; `intake` cần RabbitMQ; `worker` cần cả ba; `sender` cần PostgreSQL và MongoDB (không tính SMTP: máy chủ thư chết thì tin chờ thử lại). Redis không tính, vì thiếu Redis hệ thống vẫn chạy được, chỉ kém tức thời.
