# Báo cáo thời gian phản hồi

Trang `/reports` trả lời hai câu: khách phải chờ bao lâu mới có người trả lời, và kênh nào đang chậm. Số liệu tính bằng một aggregation pipeline trên collection `messages` của MongoDB, mỗi lần mở trang là tính lại.

## Định nghĩa

- **Thời gian phản hồi đầu tiên:** từ lúc ticket được tạo (tin đầu tiên của khách) đến câu trả lời đầu tiên của nhân viên. Mỗi ticket tính một lần; các lượt hỏi đáp sau không tính.
- **Trả lời gửi lỗi không tính**, vì khách chưa nhận được gì. Cùng quy tắc với nhãn "chờ 9 phút" trên đầu hội thoại.
- **Thuộc về ngày khách nhắn**, không phải ngày nhân viên trả lời. Ngày tính theo giờ Việt Nam.
- **Trung vị và p90, không dùng trung bình.** Một ticket bị quên ba ngày kéo trung bình lên rất cao dù mọi khách khác được trả lời trong mười phút. Trung vị cho biết khách bình thường chờ bao lâu, p90 cho biết nhóm chờ lâu.
- **Ticket chưa có trả lời được đếm riêng.** Chúng chưa có thời gian chờ để tính. Nếu giấu đi thì bỏ mặc ticket khó sẽ làm số đẹp lên. Số này gồm cả ticket bị đóng mà không trả lời.

## Mô hình dữ liệu

Mỗi tin nhắn có thêm trường `ticketCreatedAt`, chép từ ticket bên PostgreSQL.

**Vì sao cần.** Báo cáo lấy các ticket *bắt đầu* trong 30 ngày. Nếu chỉ lọc tin theo `createdAt` thì ticket cũ có tin mới cũng lọt vào, và tin giữa chừng bị hiểu nhầm là tin đầu. Muốn loại chúng phải tra lại từng ticket bằng `$lookup`. Có trường này thì một điều kiện `$match` là đủ.

**Vì sao chép ở đây an toàn.** Giá trị chép dễ lệch với bản gốc khi bản gốc đổi. Giờ tạo ticket không bao giờ đổi, nên không có gì để đồng bộ.

**Vì sao không đánh dấu "đây là tin đầu tiên".** Worker có thể chết sau khi tạo ticket và trước khi ghi tin. Lần thử lại thấy ticket đã có nên không biết tin này là tin mở đầu, và dấu bị mất. `ticketCreatedAt` đọc lại từ ticket nên chạy lại bao nhiêu lần cũng ra cùng giá trị.

**Dữ liệu cũ.** Lệnh `migrate` điền trường này cho tin đã có, lấy giờ từ PostgreSQL. Nó chỉ đụng tin còn thiếu nên dừng giữa chừng rồi chạy lại được, và các lần sau gần như không tốn gì. 500.000 tin mất khoảng 14 giây, tính cả tạo index.

## Pipeline

Mã nằm ở `backend/internal/conversation/report.go`.

| Bước | Việc |
|---|---|
| `$match` | Giữ tin của các ticket tạo trong khoảng đang xem. Đứng đầu để dùng được index |
| `$group` theo `ticketId` | Gộp mỗi ticket còn một document. `$min` lấy giờ của câu trả lời sớm nhất; `$cond` đổi tin không phải câu trả lời thành `null`, và `$min` bỏ qua `null` |
| `$set` | `$subtract` hai mốc giờ ra thời gian chờ; chưa trả lời thì là `null` |
| `$facet` | Từ cùng danh sách ticket, tính ba nhóm trong một lượt: tổng, theo ngày, theo kênh |
| `$group` với `$percentile` | Đếm ticket, đếm ticket đã trả lời, tính trung vị và p90 |

**Vì sao tính tổng riêng, không cộng từ các ngày.** Số lượng thì cộng được, trung vị thì không: trung vị của các trung vị không phải trung vị chung.

**Vì sao ngày trống được điền trong Go.** Ngày không có ticket thì `$group` không trả về dòng nào. Điền bằng một vòng lặp dễ đọc và dễ test hơn `$densify`.

`$percentile` cho kết quả gần đúng, MongoDB chỉ có cách này. So với tính chính xác bằng JavaScript trên từng tin thô (30 ngày, bốn kênh), số ticket khớp hoàn toàn, trung vị và p90 lệch nhiều nhất 54 giây trên 11 giờ rưỡi.

## Index

```
first_response: { ticketCreatedAt, ticketId, direction, createdAt, channel, delivery.status }
```

Đây là *covered index*: chứa đủ mọi trường mà pipeline đọc, nên MongoDB không phải mở document nào và không đọc nội dung tin. Integration test dùng `explain` để kiểm tra `totalDocsExamined` bằng 0, vì chỉ cần thêm một trường vào pipeline là mất tính chất này mà không có lỗi nào báo.

## Số đo ngày 01/01/2027

Cùng máy với [load test](load-test.md). Trung vị của 5 lần chạy, lúc không có tải khác, dữ liệu đã nằm trong RAM. Dữ liệu 2 triệu tin là bản gốc cộng ba bản chép lùi về quá khứ, nên số tin trong khoảng đang xem không đổi.

| Khoảng xem | Số khoá phải đọc | 500.000 tin: quét hết / index | 2 triệu tin: quét hết / index |
|---|---|---|---|
| 7 ngày | 62.985 | 143 / 132 ms | 431 / **134** ms |
| 30 ngày | 213.665 | **239** / 401 ms | 510 / **390** ms |
| 90 ngày | 483.820 | **344** / 908 ms | **641** / 871 ms |

Qua nginx và API, với 500.000 tin: 0,14 giây cho 7 ngày, 0,41 giây cho 30 ngày, 0,88 giây cho 90 ngày.

**Index không phải lúc nào cũng nhanh hơn.** Đọc một khoá qua index tốn hơn đọc một document khi quét tuần tự. Dữ liệu thử chỉ dài 90 ngày, nên xem 90 ngày là đọc gần như tất cả, và quét thẳng thắng.

**Vẫn chọn index** vì thời gian chỉ phụ thuộc khoảng đang xem, không phụ thuộc hệ thống đã chạy bao lâu: thêm 1,5 triệu tin cũ, số đo gần như đứng yên, còn quét hết thì chậm dần. Quét hết còn phải đọc cả nội dung tin, sẽ tệ hơn nhiều khi dữ liệu không còn vừa RAM (chưa đo trường hợp này). Cái giá: 16 MB index cho 500.000 tin, và mỗi lần ghi tin phải cập nhật thêm một index.

**Các cách đã thử rồi bỏ** (500.000 tin, 30 ngày):

| Cách | Thời gian | Vì sao bỏ |
|---|---|---|
| Lọc theo `createdAt`, rồi `$lookup` để loại ticket bắt đầu sớm hơn | 1.403 ms | Mỗi ticket một lần tra, hơn 20.000 lần |
| `$sort` và `$first` để lấy tin đầu của từng ticket, rồi `$lookup` câu trả lời | 1.443 ms | Như trên |
| `$group` toàn bộ tin, lọc ngày sau | 304 ms | Nhanh lúc này, nhưng chậm dần theo toàn bộ lịch sử |

## Giới hạn

- Báo cáo tải lại mỗi phút, không theo sự kiện WebSocket: lúc đông khách, mỗi tin sẽ kéo theo câu truy vấn nặng nhất hệ thống.
- Chưa đo khi nhiều người cùng mở báo cáo.
- Tính cả đêm và ngày nghỉ, chưa trừ giờ shop đóng cửa.
- Tin trả lời qua Zalo và Facebook chỉ lưu trong hệ thống nhưng vẫn được tính là đã trả lời.
- Câu trả lời gửi lỗi rồi gửi lại thành công được tính theo giờ viết lần đầu, không phải giờ khách nhận được.
- Khi cần nhanh hơn nữa: giữ sẵn một document tóm tắt cho mỗi ticket, cập nhật lúc trả lời (*computed pattern*). Khi đó chỉ đọc một document mỗi ticket, đổi lại thêm một chỗ ghi phải giữ nhất quán. Với mức dữ liệu này thì chưa đáng.
