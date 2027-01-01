# Giám sát (tuần 4)

Hợp đồng giữa code, Prometheus và Grafana. Muốn đổi tên số đo thì sửa ở đây trước.

Mục tiêu: trả lời được ba câu hỏi mà không phải đọc log. Khách có đang phải chờ không? Tin đang kẹt ở đâu? Có tin nào cần người xử lý không?

## Cách chạy

`docker compose --profile monitoring up -d` chạy thêm Prometheus (<http://localhost:9090>) và Grafana (<http://localhost:3001>, xem không cần đăng nhập, không sửa được). Không bật thì hệ thống vẫn chạy như cũ. `--profile` thay thế `COMPOSE_PROFILES` trong `.env`, nên nếu dùng cả Ollama thì thêm `--profile ai`.

Mỗi tiến trình Go mở `GET /metrics` trên chính cổng HTTP của nó. nginx không chuyển tiếp đường dẫn này nên bên ngoài không xem được. RabbitMQ có sẵn số đo ở cổng 15692.

Prometheus tìm các tiến trình qua DNS của Docker (`dns_sd_configs`), nên `--scale worker=3` thì cả ba bản đều được đo. Lấy số mỗi 5 giây, giữ 7 ngày.

## Số đo

Thời gian tính bằng giây, kiểu histogram. Nhãn chỉ nhận giá trị trong tập cố định: không đưa id ticket, email hay đường dẫn thô vào nhãn, vì mỗi giá trị mới là một chuỗi số liệu mới và vì riêng tư.

| Tên | Nhãn | Ở đâu | Ý nghĩa |
|---|---|---|---|
| `http_request_duration_seconds` | `method`, `route`, `status` | mọi tiến trình | `route` là mẫu đường dẫn như `/api/tickets/{id}`; đường dẫn lạ là `other`. Không tính WebSocket, `/metrics`, `/healthz`, `/readyz` |
| `websocket_connections` | `audience` = `agent`, `customer` | `api` | Số kết nối đang mở |
| `inbound_messages_total` | `result` = `processed`, `duplicate`, `retry`, `dead` | `worker` | Mỗi lần xử lý một tin |
| `inbound_latency_seconds` | | `worker` | Từ lúc `intake` nhận tới lúc lưu xong. Chỉ tính tin mới được lưu |
| `deliveries_total` | `result` = `sent`, `retry`, `failed` | `sender` | Mỗi lần gửi email |
| `delivery_latency_seconds` | | `sender` | Từ lúc nhân viên bấm gửi tới lúc máy chủ thư nhận |
| `deliveries_pending` | | `sender` | Số câu trả lời đang chờ gửi, đọc từ MongoDB lúc được hỏi |
| `deliveries_oldest_pending_seconds` | | `sender` | Tuổi của câu chờ lâu nhất, 0 khi không có |
| `drafts_total` | `status` = `ready`, `handoff`, `failed`, `off`, `canceled` | `assistant` | Mỗi yêu cầu soạn kết thúc |
| `draft_duration_seconds` | | `assistant` | Thời gian soạn, không tính lúc chờ `AI_RPM` |
| `model_calls_total`, `model_tokens_total` | token: `direction` = `input`, `output` | `assistant` | Chi phí AI |
| `draft_outcomes` | `outcome` | `assistant` | Nhân viên đã làm gì với nháp, đếm từ PostgreSQL |
| `db_pool_connections` | `state` = `in_use`, `idle`, `max` | tiến trình dùng PostgreSQL | Kết nối trong pool |
| `db_pool_wait_seconds_total` | | như trên | Tổng thời gian phải chờ một kết nối rảnh |

Cộng thêm số đo mặc định của Go (`go_*`, `process_*`). Số đo đọc từ database giống nhau ở mọi bản của một tiến trình nên khi truy vấn dùng `max`, không dùng `sum`. Đọc lỗi thì bỏ số đó ở lần ấy, không trả số 0 giả, và không làm hỏng các số khác.

## Bảng theo dõi

Một bảng Grafana, nạp từ file trong repo, trên xuống theo thứ tự cần biết:

1. Tổng quan: tin nhận mỗi phút, p95 từ lúc nhận tới lúc lưu, tỉ lệ request lỗi 5xx, tin trong `inbound.dead`, email đang chờ, cảnh báo đang kêu.
2. Nhận tin: tốc độ vào và xử lý, độ dài từng queue, kết quả xử lý, độ trễ p50/p95/p99.
3. API: số request, p95 theo `route`, lỗi theo mã, WebSocket đang mở, pool kết nối.
4. Gửi trả lời và AI: kết quả gửi, độ trễ, nháp theo trạng thái, nhân viên dùng nháp thế nào, lượt gọi và token.
5. Tiến trình: còn sống không, bộ nhớ, goroutine.

## Cảnh báo

| Tên | Khi nào | Làm gì |
|---|---|---|
| `ServiceDown` | Không còn bản nào của một tiến trình trả lời trong 1 phút | `docker compose ps`, xem log của tiến trình đó |
| `DeadMessages` | `inbound.dead` có tin | Xem `x-error` ở trang quản trị RabbitMQ, sửa nguyên nhân, chạy `worker replay-dead` |
| `InboundBacklog` | `inbound.messages` trên 500 tin trong 2 phút | Xem database có chậm không; tăng `--scale worker` |
| `InboundSlow` | p95 `inbound_latency_seconds` trên 5 giây trong 5 phút | Như trên |
| `DeliveryStuck` | Câu trả lời chờ gửi lâu nhất trên 5 phút | Xem máy chủ thư và log của `sender` |
| `ApiErrors` | Trên 5% request tới `api` hoặc tới `intake` (tính riêng từng tiến trình) trả 5xx trong 5 phút, và có ít nhất 0,1 request mỗi giây | Xem log theo `request_id` |
| `DraftsFailing` | Trên nửa số nháp bị `failed` trong 15 phút, từ 5 nháp trở lên | Kiểm tra key và hạn mức Gemini |

`ApiErrors` tính riêng từng tiến trình vì một lần thử sự cố thật: PostgreSQL tắt, hơn một phần ba request tới `api` bị lỗi, mà tỉ lệ gộp chỉ có 1,4% do `intake` đang nhận rất nhiều tin và vẫn trả `202`.

Giới hạn đã biết:

- Cửa sổ 5 phút làm `ApiErrors` kêu chậm nếu ngay trước sự cố có lưu lượng lớn. Đổi lại, vài lỗi lẻ không làm nó kêu.
- Tuổi câu chờ gửi tính từ lúc tạo tin, nên bấm gửi lại một câu đã hỏng từ lâu thì `DeliveryStuck` kêu ngay.
- Yêu cầu soạn nháp bị nhân viên bỏ khi còn đang chờ được hủy ở `api`, nên `drafts_total` không đếm.
- nginx không chuyển tiếp `/metrics`, nhưng cổng riêng của `api` (chỉ mở ở `127.0.0.1`) thì có.

Quy tắc có unit test bằng `promtool test rules`. Chưa nối Alertmanager: cảnh báo hiện ở Prometheus và Grafana, không gửi đi đâu.
