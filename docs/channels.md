# Kênh: gửi câu trả lời, email và web chat

Hợp đồng cho phần gửi tin ra ngoài và hai kênh thật đầu tiên. Muốn đổi thì sửa ở đây trước. Hàng đợi nhận tin: [messaging.md](messaging.md).

## Danh tính khách trên từng kênh

Mỗi ticket có thêm `customer_ref`: khách là ai **trên kênh đó**.

| Kênh | `customer_ref` | Vì sao |
|---|---|---|
| `email` | Địa chỉ email | Kênh chính là địa chỉ đó |
| `web` (khung chat) | `chat:<id phiên>` | Email trong khung chat do khách tự gõ. Dùng nó làm danh tính thì ai gõ email của người khác cũng đọc được hội thoại của họ |
| Kênh khác (Zalo, Facebook) | Id người dùng do kênh cấp, nếu không có thì email | Các kênh này nhận diện bằng id riêng |

Quy tắc "một ticket chưa đóng cho mỗi khách trên mỗi kênh" chuyển từ `(channel, customer_email)` sang `(channel, customer_ref)`. Ticket cũ lấy `customer_ref = customer_email`.

Trong tin nhận vào (`POST /api/inbound/messages` và nội dung queue), `customerRef` là trường tuỳ chọn, tối đa 200 rune, mặc định bằng `customerEmail`. Trường thêm vào là tuỳ chọn nên `version` vẫn là 1, tin cũ còn trong queue vẫn xử lý được. `customerRef` không trả ra API của nhân viên.

## Trạng thái gửi

Tin `outbound` có thêm `delivery`:

```ts
type Delivery = {
  status: "pending" | "sent" | "failed" | "unsupported";
  error?: "rejected" | "unreachable"; // chỉ có khi failed
};
```

| Trạng thái | Nghĩa |
|---|---|
| `pending` | Đã lưu, chưa gửi xong (kể cả đang chờ thử lại) |
| `sent` | Email: máy chủ thư đã nhận, không có nghĩa khách đã đọc. Web chat: đã có trong khung chat của khách |
| `failed` | Bị từ chối hẳn (`rejected`) hoặc hết lượt thử lại (`unreachable`) |
| `unsupported` | Kênh này chưa nối ra ngoài, tin chỉ nằm trong hệ thống |

Lúc nhân viên trả lời: kênh `email` → `pending`; kênh `web` có `customer_ref` bắt đầu bằng `chat:` (dấu hai chấm để không lẫn với địa chỉ email) → `sent`; còn lại → `unsupported`. Tin trả lời từ trước khi có tính năng này không có `delivery`.

## Gửi email: outbox ngay trong tin nhắn

```
nhân viên trả lời → api ghi MỘT document MongoDB: nội dung + delivery.status = "pending"
                                     ↓ sender quét mỗi giây, nhận việc
                          máy chủ SMTP → delivery.status = "sent" → ticket.changed → giao diện
```

Nếu lưu tin rồi mới đẩy vào queue thì tiến trình có thể chết ở giữa: tin đã lưu mà không bao giờ được gửi. Ghi cả hai trong một document thì hoặc có cả hai, hoặc không có gì. Đây là ý tưởng của *transactional outbox*. Bản thường gặp dùng một bảng outbox riêng trong cùng transaction; ở đây một document là đủ.

**Không thêm queue RabbitMQ.** Trạng thái gửi buộc phải có trong database để hiện lên giao diện và để không mất. Đã có nó thì đẩy thêm qua queue chỉ tạo hai nơi cùng giữ trạng thái. Chiều nhận dùng queue vì phải nhận được tin khi database chết; chiều gửi thì không có tin nào để gửi nếu database chết.

Tiến trình `sender` (PostgreSQL, MongoDB, Redis, SMTP), lặp:

1. **Nhận việc:** `findOneAndUpdate` tin `pending` có `nextAttemptAt <= now`, cũ nhất trước; tăng `attempts` và dời `nextAttemptAt` thêm 60 giây. Khoảng dời đó là thời hạn thuê: sender chết giữa chừng thì sau 60 giây sender khác nhận lại. Nhiều sender chạy cùng lúc không nhận trùng việc.
2. **Gửi** qua SMTP, hạn 20 giây cho cả phiên.
3. **Ghi kết quả,** chỉ khi `attempts` vẫn là số lúc nhận việc, để sender bị treo rồi tỉnh lại không đè kết quả mới hơn.

| Kết quả SMTP | Hành động |
|---|---|
| Máy chủ nhận thư | `sent` |
| Mã 5xx ở bước người nhận hoặc nội dung | `failed`, `rejected`: gửi lại cũng bị từ chối |
| Mã 4xx, lỗi mạng, hết giờ, lỗi đăng nhập SMTP | Thử lại sau 5 giây, 30 giây, 2 phút, 10 phút; sau đó `failed`, `unreachable` |

Lỗi đăng nhập SMTP là lỗi cấu hình của ta, không phải lỗi của người nhận, nên vẫn thử lại.

Khi `failed`: chuyển ticket từ `pending` về `open` trước, rồi mới ghi `failed`, vì khách chưa nhận được gì nên ticket vẫn cần người xử lý. Ticket đã đóng thì giữ nguyên.

Sender gửi lần lượt từng thư nên thứ tự được giữ khi không có lỗi. Đổi lại một máy chủ thư chậm sẽ làm cả hàng chờ theo.

**Ít nhất một lần.** SMTP không có cách hỏi "thư này đã nhận chưa". Sender chết sau khi máy chủ nhận thư mà chưa kịp ghi `sent` thì thư được gửi lần nữa. `Message-ID` cố định theo id tin nhắn, nên nhiều hộp thư gộp hai bản làm một, nhưng không có gì bảo đảm.

### Nội dung thư

- `From`: `MAIL_FROM`. `To`: email khách. `Subject`: `Re: <tiêu đề ticket>` (không thêm `Re:` nếu đã có).
- `Message-ID`: `<msg-<id tin>@<tên miền của MAIL_FROM>>`.
- `In-Reply-To` và `References`: `Message-ID` của thư gần nhất khách gửi trong ticket, để hộp thư xếp đúng luồng. Không có thì bỏ.
- Văn bản thuần UTF-8. Dòng đầu là `-- Trả lời phía trên dòng này --`, rồi tới nội dung, rồi tên nhân viên.
- Ký tự xuống dòng trong tiêu đề và tên bị bỏ để không chèn được header.

### `POST /api/tickets/{id}/messages/{messageId}/retry` (nhân viên)

Tin đang `failed` → `pending`, đếm lại từ đầu; ticket về `pending` theo đúng điều kiện như khi trả lời. `200 { "message": Message }`. Tin không ở `failed`: `409 not_retryable`. Ticket đã đóng vẫn gửi lại được.

## Nhận email

`POST /api/inbound/email`, do `intake` phục vụ, header `X-Inbound-Token`, body là thư gốc (`Content-Type: message/rfc822`), tối đa 1 MiB. Đây là dạng mà dịch vụ nhận thư (SES, Mailgun, Cloudflare Email) chuyển tiếp được, nên không phải tự chạy máy chủ thư.

- `externalId` = `Message-ID` (nguyên cả dấu `<>`). Thiếu, hoặc dài quá 200 rune, thì dùng `sha256:<băm của cả thư>`.
- `customerEmail`, `customerName` từ `From` (không có tên thì dùng phần trước `@`); `subject` từ `Subject`, cắt ở 200 rune.
- Nội dung: ưu tiên `text/plain`, không có thì đổi `text/html` thành văn bản. Cắt từ dòng chứa `-- Trả lời phía trên dòng này --` trở đi, và bỏ các dòng trích dẫn `>`, dòng trống và dòng giới thiệu trích dẫn (kết thúc bằng `:`) đứng ngay trước nó. Cắt ở 10000 rune.
- Tệp đính kèm bị bỏ qua; có thì thêm dòng `[Có N tệp đính kèm, chưa hỗ trợ xem]`.
- Thư tự động bị bỏ qua để hai hệ thống không trả lời nhau mãi: `Auto-Submitted` khác `no`, `Precedence` là `bulk`, `junk` hoặc `list`, `From` trùng địa chỉ của chính ta, hoặc `From` là `mailer-daemon`/`postmaster`. Trả `202 { "status": "ignored" }`.
- Thành công `202 { "status": "accepted" }`; không đọc được hoặc không còn nội dung: `400`; quá lớn: `413`; queue chết: `503`.

Hạn chế: địa chỉ `From` giả mạo được. Khi chạy thật phải để dịch vụ nhận thư kiểm tra SPF, DKIM, DMARC và loại thư không đạt.

## Web chat

### Phiên

`POST /api/inbound/chat/session` `{ "name", "email" }` → `201 { "customer": { "name", "email" } }`, đặt cookie `chat_session` (`HttpOnly`, `SameSite=Strict`, `Path=/api`, 30 ngày, `Secure` theo cấu hình). Name tối đa 120 rune, email kiểm tra như tin nhận vào.

Cookie là JWT HS256 ký bằng `CHAT_SECRET`, `aud` = `chat`, chứa id phiên ngẫu nhiên (128 bit), tên và email. Khoá khác với `JWT_SECRET`, nên token chat không bao giờ dùng được như token nhân viên. Nhờ mọi thứ nằm trong token, `intake` kiểm tra được phiên mà không cần database: database chết thì khách vẫn nhắn được.

`DELETE /api/inbound/chat/session` → `204`, xoá cookie.

### Khách gửi tin

`POST /api/inbound/chat/messages` `{ "clientMessageId": "<uuid>", "body" }` → `202 { "status": "accepted" }`. `401` khi không có phiên. Vào cùng queue với mọi kênh: `channel` = `web`, `customerRef` = `chat:<id phiên>`, `externalId` = `<id phiên>:<clientMessageId>`, `subject` = dòng đầu của tin, cắt ở 80 rune.

### Khách đọc tin

`GET /api/chat/messages` (do `api` phục vụ) → `401` khi không có phiên, hoặc:

```ts
{
  customer: { name: string; email: string };
  messages: ChatMessage[]; // cũ trước mới sau, tối đa 200 tin mới nhất, gộp mọi ticket của phiên
  closed: boolean;         // ticket gần nhất đã đóng; nhắn tiếp sẽ mở ticket mới
}
type ChatMessage = {
  id: string;
  clientMessageId?: string; // chỉ tin của khách, để ghép với bản đang chờ trên màn hình
  from: "customer" | "agent";
  authorName: string;
  body: string;
  createdAt: string;
};
```

Không trả `ticketId`, trạng thái nội bộ hay email nhân viên.

`GET /api/chat/ws`: như `/api/ws` nhưng xác thực bằng `chat_session`, và sự kiện là `{ "type": "ready" }`, `{ "type": "resync" }`, `{ "type": "changed" }`. Mỗi phiên tối đa 5 kết nối, quá thì đóng với mã 1008. Khách chỉ nhận sự kiện của phiên mình: `api` nhận `ticket.changed` từ Redis, phát cho nhân viên trước, rồi nếu đang có khách nối thì tra `customer_ref` của ticket để biết báo cho ai.

### Giới hạn

Ai cũng mở được khung chat, nên nginx giới hạn theo IP cho `/api/inbound/chat/`: 2 request mỗi giây, cho dồn 10. Quá thì `429` với body JSON `{ "error": { "code": "too_many_requests", "message": "Bạn gửi hơi nhanh, vui lòng thử lại sau ít giây" } }`.

### Trang và khung nhúng

- `/chat`: khung chat cho khách, trang Vite riêng (`chat.html`), không tải mã của giao diện nhân viên.
- `/widget.js`: thẻ `<script src="…/widget.js" async></script>` thêm nút chat nổi, bấm vào mở iframe tới `/chat`.
- `/demo`: trang cửa hàng giả có gắn khung chat, để thử.

`/chat` cho phép nhúng trong cùng origin (`X-Frame-Options: SAMEORIGIN`), các trang khác vẫn `DENY`. Muốn nhúng vào web thật phải đặt khung chat ở tên miền con của web đó và khai báo `frame-ancestors`, vì cookie `SameSite=Strict` không đi theo iframe khác site.

## Cấu hình mới

| Biến | Tiến trình | Mặc định trong compose |
|---|---|---|
| `CHAT_SECRET` (tối thiểu 32 byte) | `intake`, `api` | khoá chỉ dùng cục bộ |
| `COOKIE_SECURE` | thêm `intake` | `false` |
| `MAIL_FROM` | `sender`, `intake` | `Hỗ trợ <support@example.com>` |
| `SMTP_ADDR` | `sender` | `mailpit:1025` |
| `SMTP_USERNAME`, `SMTP_PASSWORD` | `sender` | rỗng: không đăng nhập |
| `SMTP_TLS` | `sender` | `none`; giá trị khác là `starttls` |

Có `SMTP_USERNAME` mà `SMTP_TLS=none` thì `sender` từ chối khởi động, để mật khẩu không đi dạng rõ.

Mailpit là hộp thư giả: nhận mọi thư, không chuyển cho ai, xem tại <http://localhost:8025>.
