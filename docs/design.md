# Thiết kế giao diện

Người dùng là nhân viên hỗ trợ, mở màn hình này cả ngày. Mỗi lần nhìn vào họ cần biết ngay: **ai đang chờ, chờ bao lâu, và tôi trả lời thế nào**. Giao diện phải dày thông tin nhưng yên tĩnh: màu mạnh chỉ dành cho việc cần làm.

## Bố cục

| Vùng | Rộng | Nội dung |
|---|---|---|
| Thanh bên | 232px | Tên sản phẩm, nút tìm nhanh, các hộp kèm số lượng, báo cáo, tài khoản |
| Danh sách | 360px | Tên hộp, ô tìm kiếm, các ticket |
| Hội thoại | phần còn lại | Đầu trang, tin nhắn, ô soạn |
| Thông tin khách | 300px | Khách hàng, ticket, các ticket khác của khách |

- Từ 1280px: đủ bốn vùng; vùng thông tin ẩn/hiện được và nhớ lựa chọn.
- 1024–1279px: thông tin khách mở dạng ngăn kéo bên phải.
- 768–1023px: thanh bên thu còn 56px chỉ có icon, kèm tooltip.
- Dưới 768px: một cột mỗi lúc. Danh sách ↔ hội thoại có nút quay lại; thanh bên mở dạng ngăn kéo trái.
- Chỉ từng vùng tự cuộn, trang không cuộn. Dùng `100dvh`.

## Ngôn ngữ thị giác

- **Chữ:** Be Vietnam Pro (tự host, 400/500/600), vì dấu tiếng Việt được vẽ chủ ý. Cỡ 13px cho phụ, 14px cho chính, 16px cho tiêu đề hội thoại, 20px chỉ ở trang đăng nhập. Chữ số dùng `tabular-nums` ở nơi cần so hàng.
- **Màu:** nền trung tính hơi lạnh, một màu nhấn xanh mòng két đậm. Hổ phách chỉ dành cho "cần trả lời". Đỏ chỉ dành cho lỗi. Không gradient, không đổ bóng trang trí; bóng chỉ có ở lớp nổi (menu, hộp thoại, toast).
- **Hình khối:** bo góc 6px cho nút và ô nhập, 10px cho bong bóng và hộp thoại. Ngăn cách vùng bằng đường kẻ 1px, không bọc mọi thứ trong thẻ.
- **Khoảng cách:** bội số của 4px.
- **Chuyển động:** 120–180ms, chỉ để giải thích thay đổi (ngăn kéo, menu, tin mới). Tắt khi `prefers-reduced-motion`.

Màu khai báo thành token ngữ nghĩa trong `src/index.css`; component không dùng mã màu trực tiếp.

| Token | Sáng | Tối |
|---|---|---|
| `background` | `oklch(1 0 0)` | `oklch(0.19 0.01 220)` |
| `surface` (thanh bên, nền hội thoại) | `oklch(0.975 0.004 210)` | `oklch(0.165 0.01 220)` |
| `foreground` | `oklch(0.24 0.015 220)` | `oklch(0.94 0.005 210)` |
| `muted-foreground` | `oklch(0.49 0.015 220)` | `oklch(0.71 0.012 215)` |
| `border` | `oklch(0.905 0.006 210)` | `oklch(0.3 0.012 220)` |
| `accent` (nền hover, đang chọn) | `oklch(0.945 0.012 200)` | `oklch(0.26 0.018 210)` |
| `primary` | `oklch(0.45 0.08 200)` | `oklch(0.74 0.09 195)` |
| `waiting` | `oklch(0.52 0.115 65)` trên `oklch(0.96 0.035 80)` | `oklch(0.83 0.11 80)` trên `oklch(0.3 0.045 70)` |
| `destructive` | `oklch(0.52 0.18 27)` | `oklch(0.72 0.15 25)` |

Chữ thường phải đạt tương phản 4.5:1, icon và viền điều khiển 3:1, ở cả hai chế độ.

**Ảnh chữ cái** dùng sáu sắc nhạt (`avatar-1` … `avatar-6`), chọn cố định theo email khách, để nhận ra cùng một người giữa danh sách, hội thoại và vùng thông tin. Nhân viên dùng `primary`. Đây là chỗ duy nhất có nhiều màu.

**Thanh cuộn** mảnh, màu theo token, ở cả hai chế độ.

## Trạng thái ticket

| API | Nhãn | Hiển thị |
|---|---|---|
| `open` | Cần trả lời | Màu `waiting`, chấm đặc |
| `pending` | Chờ khách | Trung tính, icon đồng hồ |
| `closed` | Đã đóng | Trung tính nhạt, icon dấu tích |

Không bao giờ chỉ dùng màu để phân biệt.

## Nhãn ticket

- **Gấp:** nền `foreground`, chữ `background`, icon và chữ "Gấp". Đậm nhất trong danh sách nhưng không dùng thêm màu: hổ phách đã nghĩa là "cần trả lời", đỏ đã nghĩa là lỗi. Ticket đã đóng thì nhãn này nhạt đi, vì không còn việc phải làm. Không gấp thì không hiện gì.
- **Chủ đề:** chữ thường màu phụ, không có nền, vì chỉ để nhận biết.
- Ở danh sách và đầu trang hội thoại chỉ để đọc; sửa ở vùng thông tin.

## Từng phần

**Thanh bên.** Hộp: Cần trả lời, Chờ khách, Đã đóng, Tất cả; số lượng lấy từ `/api/tickets/counts`. Mặc định mở "Cần trả lời". Cuối thanh là menu tài khoản: tên, email, giao diện Sáng/Tối/Theo hệ thống, phím tắt, đăng xuất.

**Danh sách.** Mỗi dòng: ảnh chữ cái đầu, tên khách (đậm khi cần trả lời), thời gian tương đối màu trung tính, tiêu đề, nhãn gấp, một dòng xem trước, chủ đề, icon kênh. Nhãn trạng thái chỉ hiện ở hộp "Tất cả" hoặc khi tìm kiếm, vì trong các hộp khác nó lặp lại điều đã biết. Dòng đang chọn có nền `accent` và vạch `primary` bên trái. Cuộn gần cuối thì tự tải thêm, vẫn có nút bấm.

**Lọc.** Dưới ô tìm kiếm: menu chủ đề (tất cả, từng chủ đề, chưa phân loại) và nút bật/tắt "Gấp". Bộ lọc giữ nguyên khi đổi hộp, kết hợp với tìm kiếm. Không có kết quả thì nói rõ là do bộ lọc và có nút "Bỏ lọc". Danh sách vẫn sắp theo thời gian: đẩy việc gấp lên đầu sẽ làm dòng nhảy chỗ khi AI gán nhãn.

**URL là nguồn sự thật.** `/tickets/:id?box=open&topic=shipping&urgent=1&q=...`: tải lại trang, quay lại và gửi link đều giữ nguyên ngữ cảnh.

**Đầu trang hội thoại.** Tiêu đề; dòng dưới gồm trạng thái, nhãn gấp, tên khách, kênh. Ticket vừa gấp vừa đang chờ mà thiếu chỗ thì ẩn trạng thái trước ("chờ 9 phút" đã nói điều đó), rồi kênh, rồi tên khách. Ticket cần trả lời có thêm "chờ 9 phút", tính từ tin đầu tiên của khách mà chưa ai trả lời, chứ không phải tin cuối: khách nhắn ba lần thì đã chờ từ lần đầu.

**Hội thoại.** Cột nội dung rộng tối đa 760px ở giữa, có ảnh chữ cái cạnh nhóm tin của khách. Nhóm theo ngày ("Hôm nay", "Hôm qua", ngày đầy đủ). Tin liên tiếp của cùng người trong 5 phút gộp nhóm, chỉ hiện tên một lần. Khách bên trái nền `background`, nhân viên bên phải nền pha `primary` nhạt. Rộng tối đa khoảng 65 ký tự. Link trong tin bấm được (`http`/`https`, mở tab mới, `rel="noopener noreferrer"`), không bao giờ render HTML. Mở ticket thì cuộn xuống cuối; đang đọc tin cũ mà có tin mới thì hiện nút "Tin mới" chứ không tự kéo.

**Ô soạn.** Tự cao theo nội dung, tối đa 40% chiều cao. `Ctrl/⌘+Enter` để gửi, có ghi chú phím tắt. Có bản nháp thì danh sách hiện "Bản nháp". Lỗi gửi hiện ngay tại ô soạn kèm "Thử lại".

**Nháp của AI.** Nằm ngay trên ô soạn, cùng cột 760px, là một dải gọn chứ không phải cửa sổ chat thứ hai. Luôn ghi rõ "AI soạn nháp" để không nhầm với tin đã gửi, và không dùng màu riêng cho AI.
- Đang soạn: một dòng "AI đang soạn nháp", không chiếm chỗ của nháp.
- Có nháp: nội dung, các nguồn bấm để xem nguyên đoạn, nút "Dùng nháp", "Soạn lại", "Bỏ". "Dùng nháp" chép vào ô soạn để sửa, không gửi thẳng; ô soạn đang có chữ thì hỏi trước khi thay.
- Đang soạn: có nút "Bỏ", để dòng chờ không treo mãi khi tiến trình AI không chạy.
- Cần người: lý do và ghi chú ngắn, không có nút dùng.
- Lỗi: một dòng nói lý do và "Thử lại". Hết lượt gọi miễn phí thì nói đúng như vậy.
- Nháp dài thì thu gọn; khung tin nhắn luôn còn đủ chỗ đọc, nhất là trên điện thoại.
- Nháp mới tới không được giật ô soạn hay cướp focus khi nhân viên đang gõ.

**Sửa nhãn.** Trong "Ticket này" của vùng thông tin, chủ đề và mức độ là hai menu. Nhãn do AI đặt có ghi "AI chọn"; nhân viên đã sửa thì không ghi gì. Chưa ai đánh giá thì ghi "Chưa phân loại" và "Chưa đánh giá", không ghi "Bình thường". Đổi xong có hiệu lực ngay, lỗi thì báo bằng toast và trở về nhãn cũ.

**Đóng ticket.** Không hỏi xác nhận vì mở lại được; hiện toast có nút "Mở lại". Gọi là "Mở lại" chứ không phải "Hoàn tác": ticket đang chờ khách khi mở lại sẽ thành "Cần trả lời".

**Báo cáo thời gian phản hồi (`/reports?days=7&channel=email`).** Mở từ thanh bên hoặc tìm nhanh; chiếm cả vùng danh sách và hội thoại. Từ trên xuống: chọn khoảng thời gian và kênh, ba con số chính, cột trung vị theo ngày, bảng theo kênh.
- Một màu `primary` cho mọi cột. Không tô đỏ hay hổ phách ngày chậm, vì hệ thống không biết mức nào là chậm với shop.
- Trục chia theo mốc đồng hồ (15 phút, 2 giờ), không chia theo số lẻ.
- Rê hoặc chạm cả cột ngày để xem số, không cần trúng thanh. Người dùng bàn phím và trình đọc màn hình dùng bảng "Xem số liệu từng ngày".
- Ngày chưa có trả lời thì để trống, không vẽ cột bằng 0: 0 sẽ bị đọc thành "trả lời ngay".
- Đổi khoảng thời gian thì số cũ mờ đi cho tới khi có số mới, trang không nhảy.

**Tìm nhanh (`Ctrl/⌘+K`).** Tìm ticket trên mọi hộp, chuyển hộp, đổi giao diện, đăng xuất.

**Phím tắt.** `J`/`K` ticket sau/trước, `/` tìm kiếm, `R` trả lời, `?` bảng phím tắt. Không kích hoạt khi đang gõ hoặc đang mở hộp thoại.

**Trạng thái chờ, rỗng, lỗi.** Khung xương đúng hình nội dung, chỉ ở lần tải đầu. Trạng thái rỗng nói đúng tình huống: hết việc, không tìm thấy, chưa chọn ticket, ticket không tồn tại. Lỗi polling khi đã có dữ liệu chỉ hiện dải mảnh "Mất kết nối, đang thử lại", không che nội dung.

**Đăng nhập.** Một cột gọn giữa trang, có tên sản phẩm, nút hiện mật khẩu, lỗi ngay trên nút.

## Câu chữ

Ngắn, chủ động, không cảm thán, không thuật ngữ kỹ thuật. Nút gọi tên đúng hành động ("Gửi trả lời", "Đóng ticket").

## Không làm

Không hiển thị tính năng chưa có (gán người), không số liệu giả, không trạng thái "đang online" khi hệ thống không biết.
