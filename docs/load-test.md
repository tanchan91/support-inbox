# Load test (tuần 4)

Dùng k6, chạy trong container cùng máy với hệ thống, trên một bộ compose riêng để không đụng dữ liệu demo.

## Câu hỏi cần trả lời

1. `intake` nhận được bao nhiêu tin mỗi giây trước khi chậm, và `worker` xử lý kịp bao nhiêu?
2. Với nhiều dữ liệu, các API nhân viên hay dùng nhất nhanh tới đâu?
3. Khi nhiều nhân viên cùng mở hộp thư lúc tin đổ về, điều gì hỏng trước? Mỗi sự kiện khiến mọi trình duyệt cùng tải lại, nên đây là nghi phạm số một.

## Cách đo

- **Tốc độ đến cố định** (`constant-arrival-rate`, `ramping-arrival-rate`), không phải số người dùng cố định. Với số người dùng cố định, hệ thống chậm thì k6 cũng gửi chậm theo và con số trông đẹp hơn thật (coordinated omission).
- `dropped_iterations` phải bằng 0. Khác 0 nghĩa là máy đo không theo kịp, kết quả đó không dùng được.
- Dữ liệu nền: 50.000 ticket, 500.000 tin nhắn, tạo thẳng trong database.
- Mỗi kết quả ghi kèm commit, máy, số bản của từng tiến trình.
- Không tin một mình k6: đếm lại tin trong MongoDB sau khi chạy để biết có mất hay trùng.

## Kịch bản (`loadtest/`)

| File | Việc | Đạt khi |
|---|---|---|
| `seed.mjs` | Tạo dữ liệu nền, chạy lại không nhân đôi | |
| `inbound.js` | Gửi tin vào `/api/inbound/messages`, tốc độ theo `RATE`, mỗi tin một `externalId` mới | lỗi < 0,1%, p95 < 200 ms |
| `agents.js` | Gọi API như nhân viên: danh sách, đếm, mở ticket, tin nhắn, tìm kiếm, trả lời | lỗi < 0,1%, p95 < 200 ms |
| `inbox-open.js` | `AGENTS` trình duyệt mở WebSocket và tải lại đúng như giao diện thật khi có sự kiện, trong lúc tin đến ở `RATE` | lỗi < 0,1%, p95 < 300 ms, sự kiện đến < 1 giây |
| `verify.mjs` | Đếm tin theo mã lần chạy trong MongoDB, in số thiếu, số trùng, số còn trong queue | thiếu 0, trùng 0 |

## Chạy

Cần một bộ compose riêng tên `support-inbox-load`; script từ chối chạy trên bộ `support-inbox`. `loadtest/compose.env` thay cho `.env`: để trống key Gemini nên không tốn lượt gọi, và đổi cổng để chạy cạnh bộ demo.

```powershell
docker compose -p support-inbox-load --env-file loadtest/compose.env up -d --build --wait web worker sender assistant prometheus grafana
```

```powershell
node loadtest/seed.mjs
```

```powershell
node loadtest/run.mjs inbox-open AGENTS=100 RATE=10 DURATION=40s
```

```powershell
node loadtest/verify.mjs <RUN>
```

Dọn bằng `docker compose -p support-inbox-load --env-file loadtest/compose.env down -v`.

## Kết quả ngày 01/01/2027

Máy: AMD Ryzen 5 7500F (6 nhân, 12 luồng), RAM 16 GB, Docker Desktop trên Windows được cấp 12 CPU và 7,6 GB. Mỗi tiến trình một bản. k6 và bộ demo chạy trên cùng máy. Code nền là commit `3007611` cộng phần giám sát. Hai bộ số dưới đây chạy cùng kịch bản, mỗi bộ bắt đầu từ dữ liệu vừa nạp lại. "11 tin/s" là 10 tin thường và 1 tin thăm dò.

| Kịch bản | Số đo | Trước | Sau |
|---|---|---|---|
| 100 trình duyệt, 11 tin/s | request lỗi | 28,9% | 0% |
| | lượt đọc mỗi giây | 985 | 235 |
| | p95 tải danh sách / đếm | 73 / 87 ms | 84 / 92 ms |
| | CPU PostgreSQL (trung vị) | 3,7 nhân | 0,8 nhân |
| | sự kiện tới WebSocket, p95 | 61 ms | 15 ms |
| 200 trình duyệt, 11 tin/s | request lỗi | 51,4% | 0% |
| | p95 tải danh sách / đếm | 247 / 267 ms | 186 / 196 ms |
| Nhận 300 tin/s | lỗi; p95 | 0%; 9 ms | 0%; 9 ms |
| Nhận 800 tin/s | request lỗi | 11,8% | 0% |
| | tin đã nhận bị mất / trùng | 0 / 0 | 0 / 0 |
| API nhân viên, 40 thao tác/s | p95 chậm nhất (tìm kiếm) | 113 ms | 126 ms |

p95 "trước" ở 100 trình duyệt trông nhỏ hơn vì hơn một phần tư request bị trả lỗi ngay, không phải vì nhanh hơn.

### Cái gì hỏng trước

Nghi phạm ban đầu là việc mọi trình duyệt cùng tải lại. Điều đó đúng, nhưng thứ gãy đầu tiên lại là nginx.

1. **nginx hết cổng.** Nó mở một kết nối TCP mới cho mỗi request tới backend. Kết nối đóng rồi vẫn giữ cổng 60 giây, mà container chỉ có 28.232 cổng, nên trần là khoảng 470 request/s. Trong lúc đó Go không ghi nhận lỗi nào, vì request chưa tới nơi. Bằng chứng: ở lượt 800 tin/s, nginx nhận được 28.231 tin rồi bắt đầu trả `502`. Sửa: dùng lại kết nối (`keepalive` trong `upstream`).
2. **Tải lại quá dày.** Mỗi tin sinh hai sự kiện (worker lưu tin, rồi assistant kết thúc yêu cầu soạn), và mỗi trình duyệt tải lại danh sách khoảng 5 lần mỗi giây. Câu đếm theo trạng thái quét cả 50.000 dòng, khoảng 10 ms một lần. Sửa: danh sách và số đếm tải lại tối đa mỗi giây một lần; hội thoại đang mở vẫn cập nhật ngay.

Chỉ sửa nginx (`GAP=0`) thì hết lỗi, nhưng PostgreSQL dùng tới 6,6 nhân: bỏ nút thắt thứ nhất làm lộ nút thắt thứ hai. Lượt này chạy sau các lượt khác, không phải từ dữ liệu sạch, nên chỉ dùng để xem xu hướng.

### Giới hạn hiện tại

- **Trình duyệt mở cùng lúc:** 200 thì đạt. 500 thì không lỗi nhưng p95 là 776 ms, vượt ngưỡng 300 ms. Nghẽn ở PostgreSQL (6,6 nhân) và pool 12 kết nối. Bước tiếp theo nếu cần: dùng chung kết quả đếm trong `api` vài trăm mili giây, và rải ngẫu nhiên thời điểm tải lại.
- **Xử lý tin:** một `worker` lưu được khoảng 570 tin/s. Ở 800 tin/s, `intake` vẫn nhận hết nhưng hàng đợi dồn tới 9.200 tin, và tin chờ tới 25 giây (p95). Đó đúng là việc của hàng đợi: chậm chứ không mất.
- **`--scale worker=3`** ở 800 tin/s giữ hàng đợi dưới 400 tin. Nhưng k6 bỏ lỡ 201 lượt gửi, nên theo quy tắc ở trên số đo đó không dùng được; nó chỉ gợi ý rằng lúc này cả máy đã quá tải.
- **Tìm kiếm** quét tuần tự, p95 khoảng 110 đến 130 ms với 50.000 ticket.

### Số đo này không nói lên điều gì

- k6, database và ứng dụng tranh nhau một CPU, nên đây không phải năng lực khi chạy thật trên nhiều máy.
- Mỗi kịch bản chỉ chạy một lần, 30 đến 40 giây. Chưa thử chạy nhiều giờ.
- Kịch bản mở hộp thư chỉ mô phỏng trang danh sách, không mô phỏng trang đang mở một hội thoại.
- Không có key Gemini, nên chưa đo tải của phần soạn nháp.
- `event_latency` đoán sự kiện thuộc tin thăm dò nào theo thời điểm đến, nên sai nếu sự kiện trễ quá 10 giây.
