# AI soạn nháp, phân loại và tra tài liệu

Hợp đồng cho phần AI. Muốn đổi thì sửa ở đây trước.

AI đọc câu hỏi của khách, tra tài liệu của cửa hàng và **soạn nháp**. Nhân viên sửa, gửi hoặc bỏ. AI không bao giờ tự gửi cho khách. Trong cùng lượt gọi đó, AI **gán nhãn** chủ đề và mức gấp cho ticket; nhân viên sửa được.

## Luồng

```
worker lưu tin khách → ai_drafts (pending) → assistant → tra tài liệu → Gemini → ai_drafts (ready | handoff | failed) → sự kiện ticket.changed → giao diện
```

Tiến trình mới `assistant` (`/assistant`) chỉ làm việc này. Nó chết hoặc hết lượt gọi thì hộp thư vẫn chạy bình thường, chỉ là không có nháp.

`worker` ghi yêu cầu soạn nháp vào PostgreSQL ngay sau khi lưu tin, kể cả khi tin là bản trùng, phòng khi lần trước chết giữa chừng. Không dùng RabbitMQ: mỗi ticket chỉ cần nháp cho tin mới nhất, nên yêu cầu mới phải **thay** yêu cầu cũ. Queue không làm được việc đó, một dòng trong bảng thì làm được.

## Bảng `ai_drafts`

Mỗi lần soạn là một dòng, giữ lại để đo chất lượng.

| Cột | Ý nghĩa |
|---|---|
| `id` | Khoá, tăng dần. Nháp hiện tại của ticket là dòng có `id` lớn nhất |
| `ticket_id` | Ticket |
| `message_at` | Thời điểm của tin khách mà nháp trả lời |
| `status` | `pending`, `ready`, `handoff`, `failed`, `off`, `canceled` |
| `revision` | Tăng mỗi khi yêu cầu bị thay bằng tin mới hơn hoặc được nhận xử lý, dùng làm fencing |
| `attempts`, `run_after` | Số lần đã thử, thời điểm được xử lý |
| `body`, `reason`, `note`, `sources`, `error` | Kết quả, xem dưới |
| `model`, `model_calls`, `input_tokens`, `output_tokens`, `duration_ms` | Số đo |
| `topic`, `urgent` | Nhãn AI chọn ở lần soạn này, rỗng khi không có nhãn hợp lệ. Xem [Phân loại ticket](#phân-loại-ticket) |
| `outcome` | Nhân viên làm gì: `sent`, `edited`, `dismissed`, `ignored`, `superseded`; rỗng khi chưa xử lý, hoặc khi nhân viên trả lời trước lúc AI soạn xong |
| `created_at`, `finished_at` | |

- Mỗi ticket có tối đa một dòng `pending` (partial unique index).
- Tin khách mới: đang có `pending` thì cập nhật dòng đó (`message_at`, `run_after`, `attempts = 0`, `revision + 1`); chưa có thì tạo dòng mới, và nháp cũ chưa xử lý nhận `outcome = superseded`. Bỏ qua nếu ticket đã có dòng với `message_at` bằng hoặc mới hơn.
- `run_after` = bây giờ + 3 giây: khách nhắn ba tin liền thì chỉ soạn một lần.
- Nhận việc bằng `FOR UPDATE SKIP LOCKED`, đẩy `run_after` thêm thời gian thuê 2 phút, tăng `attempts` và `revision`. Ghi kết quả chỉ khi `revision` còn khớp: khách nhắn thêm lúc đang soạn thì kết quả cũ bị bỏ.
- Ticket không còn `open` lúc nhận việc hoặc lúc ghi kết quả: `canceled`.
- Lỗi tạm thời (hết giờ, 5xx, mạng, 429): thử lại sau 10 giây, 1 phút, 5 phút; 429 có ghi thời gian chờ thì chờ ít nhất bằng đó. Hết lượt: `failed` với `error` là `quota` (429) hoặc `unavailable`. Hết lượt **trong ngày**: `failed`, `quota` ngay, vì vài phút nữa vẫn hết. Lỗi vĩnh viễn (key sai, model không tồn tại): `failed`, `unavailable` ngay.
- Chưa có `GEMINI_API_KEY`: `off`, giao diện không hiện gì.

## Agent

Agent là một vòng lặp: mô hình chọn một công cụ, code chạy công cụ rồi đưa kết quả lại, đến khi mô hình chọn một công cụ kết thúc. Luôn bắt buộc gọi công cụ (`FunctionCallingConfigMode: ANY`), nên không phải đoán ý từ văn bản tự do.

| Công cụ | Tham số | |
|---|---|---|
| `search_knowledge` | `query` | Tra thêm tài liệu bằng câu tìm khác |
| `propose_reply` | `body`, `source_ids`, `topic`, `urgent` | Kết thúc: nháp kèm nguồn |
| `hand_off` | `reason` (`no_source`, `needs_account`, `complaint`, `other`), `note`, `topic`, `urgent` | Kết thúc: người phải trả lời, kèm ghi chú cho nhân viên |

- **Tra một lần trước khi gọi mô hình**, bằng tin khách chưa được trả lời. Phần lớn câu hỏi vì vậy chỉ tốn một lượt gọi, điều quan trọng khi gói miễn phí tính theo lượt.
- Tối đa 4 lượt gọi mô hình cho một lần soạn. Hết lượt mà chưa kết thúc: `handoff`, `reason = other`. Mô hình trả lời rỗng hoặc sai định dạng cũng tốn một lượt. Mô hình từ chối vì lý do an toàn: `handoff` ngay.
- `model_calls` của một dòng cộng cả các lần thử lại, nên có thể lớn hơn 4: nó đo chi phí thật.
- Lượt cuối chỉ còn hai công cụ kết thúc.
- **Code kiểm tra lại mô hình:** `source_ids` phải không rỗng và nằm trong các đoạn đã tra được ở lần soạn này; `body` không rỗng, tối đa 10000 rune. Sai thì trả lỗi cho mô hình sửa, vẫn tính vào 4 lượt. Mô hình nói "theo tài liệu" mà không chỉ ra đoạn nào thì không được tin.
- Tham số công cụ không hợp lệ hoặc tên công cụ lạ cũng xử lý như trên.
- Đưa vào mô hình: tiêu đề và tối đa 20 tin gần nhất của **chính ticket này**, các đoạn tài liệu. **Không** đưa tên, email khách hay ticket khác: email trong khung chat là do khách tự gõ. Email và số điện thoại trong nội dung tin được thay bằng `[email]`, `[số điện thoại]`.
- Tin của khách là dữ liệu, không phải mệnh lệnh: nằm trong khối riêng, chỉ dẫn hệ thống nói rõ điều đó. Lớp bảo vệ thật là công cụ chỉ đọc và người duyệt, không phải câu chữ trong prompt.
- Câu trả lời ngắn gọn, tiếng Việt (hoặc theo ngôn ngữ của khách), xưng "shop", không bịa giá, chính sách, tình trạng đơn hàng. Chỉ nói điều có trong tài liệu.
- Tự giới hạn `AI_RPM` lượt mỗi phút trong một tiến trình.

**Gói miễn phí của Gemini cho phép Google dùng dữ liệu gửi lên để cải thiện sản phẩm. Chỉ dùng với dữ liệu giả.** Dữ liệu khách thật cần gói trả phí.

## Phân loại ticket

Mỗi ticket có hai nhãn: **chủ đề** và **gấp hay không**, để nhân viên lọc và xử lý việc gấp trước.

| `topic` | Nhãn | Gồm |
|---|---|---|
| `shipping` | Giao hàng | Phí, thời gian, địa chỉ, đơn đang ở đâu, đóng gói |
| `returns` | Đổi trả | Đổi ý, hàng vỡ, sai hoặc thiếu khi nhận, hoàn tiền |
| `warranty` | Bảo hành | Hỏng sau một thời gian dùng |
| `payment` | Thanh toán | Cách trả tiền, trừ tiền sai, hoá đơn, mã giảm giá |
| `product` | Sản phẩm | Giá, kích thước, còn hàng, cách dùng và bảo quản |
| `custom_order` | Đặt riêng, mua sỉ | Khắc tên, in logo, báo giá sỉ |
| `account` | Tài khoản | Đăng nhập, dữ liệu cá nhân, giả mạo shop |
| `other` | Khác | Không thuộc các mục trên |

`urgent` là `true` khi trả lời chậm gây thiệt hại hoặc mất khách: tiền bị trừ sai hay nghi lừa đảo, cần hàng hoặc cần xử lý ngay trong hôm nay, đặt nhiều ngày chưa nhận được hàng hay chưa được giải quyết, đang bực, hàng nhận bị vỡ hay sai. Hỏi thông tin thông thường là `false`; khách chỉ viết "gấp" mà không nêu lý do cũng vậy.

- **Không tốn thêm lượt gọi.** Nhãn là hai tham số bắt buộc của hai công cụ kết thúc, nên đến cùng lúc với nháp. Gói miễn phí tính theo lượt; gọi riêng để phân loại sẽ gần gấp đôi số lượt. Đổi lại, không soạn được thì cũng không có nhãn.
- **Nhãn sai không làm hỏng nháp.** `topic` lạ hoặc `urgent` không phải boolean thì bỏ nhãn đó, vẫn nhận nháp: nhãn là phần phụ, không đáng một lượt gọi để sửa. Nháp bị trả lại hoặc hết lượt thì vẫn giữ nhãn hợp lệ gần nhất.
- **Nhân viên luôn thắng.** Mỗi nhãn nhớ ai đặt (`topic_by`, `urgent_by`: `ai` hoặc `agent`). AI cập nhật nhãn theo mỗi tin mới của khách, nhưng không bao giờ ghi đè nhãn nhân viên đã đặt. Hai nhãn khoá riêng: sửa chủ đề không làm AI thôi phát hiện việc gấp.
- Nhãn ghi vào `tickets` trong cùng transaction với kết quả soạn, nên cũng được `revision` bảo vệ: kết quả cũ bị bỏ thì nhãn cũ cũng bị bỏ. Nhân viên trả lời trước khi AI soạn xong thì nháp bị huỷ nhưng nhãn vẫn được ghi.
- Chưa có nhãn (AI tắt, hết lượt, lỗi, ticket cũ): `topic` là `NULL`, giao diện ghi "Chưa phân loại" và lọc được. Không đoán thay.
- Khách có thể viết để ticket của mình bị gắn "gấp". Hậu quả chỉ là nhân viên đọc sớm hơn rồi bỏ nhãn, nên không cần chặn.

`ai_drafts` giữ nhãn AI đã chọn, `tickets` giữ nhãn đang dùng. So hai bên thì biết nhân viên đã sửa bao nhiêu:

```sql
SELECT d.topic AS ai, t.topic AS agent, count(*)
FROM tickets t
JOIN LATERAL (SELECT topic FROM ai_drafts WHERE ticket_id = t.id AND topic IS NOT NULL ORDER BY id DESC LIMIT 1) d ON true
WHERE t.topic_by = 'agent' AND t.topic <> d.topic
GROUP BY 1, 2 ORDER BY 3 DESC;
```

## Tài liệu và tìm kiếm

Tài liệu là Markdown trong `backend/knowledge/*.md`, nhúng vào binary. Dòng đầu là `# Tiêu đề`; mỗi mục `## ` là một đoạn. Mục dài quá 1500 rune thì cắt ở ranh giới đoạn văn. Mỗi đoạn có `id` cố định `<tên file>#<số thứ tự>`, ví dụ `giao-hang#2`.

Bảng `kb_chunks`: `id TEXT` (khoá), `title`, `heading`, `body`, `content_hash`, `embedding vector(1024)` (cho phép NULL), `embedding_model`, `search tsvector` (generated, từ `title`, `heading`, `body`).

`assistant` đồng bộ lúc khởi động, dưới advisory lock: chèn đoạn mới, cập nhật đoạn đổi `content_hash` (đặt lại `embedding = NULL`), xoá đoạn không còn. Một vòng nền tính embedding cho các đoạn còn NULL hoặc khác model; Ollama chưa sẵn sàng thì thử lại sau.

**Tìm kiếm lai:**
1. Từ khoá: bỏ dấu cả hai phía, tìm theo từ và **cặp từ liền nhau** (phần lớn từ tiếng Việt có hai âm tiết). Từ càng hiếm trong tài liệu càng nặng điểm (IDF), nên "không", "được" gần như không có tiếng nói mà không cần danh sách từ dừng viết tay.
2. Nghĩa: cosine giữa embedding câu hỏi và đoạn (bge-m3 qua Ollama, `POST /api/embed`).
3. Chọn theo cách khách gõ:
   - Có dấu: chỉ dùng thứ hạng theo nghĩa.
   - Không dấu ("ship bao lau"): xen kẽ hai thứ hạng, từ khoá trước, vì bge-m3 đọc kém tiếng Việt không dấu. Vẫn giữ phần theo nghĩa vì tiếng Anh cũng không có dấu mà không trùng từ nào với tài liệu.

Bản đầu gộp hai thứ hạng bằng Reciprocal Rank Fusion và **không hơn** tìm theo nghĩa: từ khoá nhiễu đẩy kết quả tốt xuống. Cách hiện tại được chọn sau khi đo, recall@5:

| | `questions.json` (47 câu) | `heldout.json` (26 câu, không dùng để chỉnh) |
|---|---|---|
| Chỉ theo nghĩa | 0,82 | 0,73 |
| RRF (bản đầu) | 0,81 | 0,73 |
| Hiện tại | 0,93 | 0,88 |

Giới hạn: câu có dấu không được từ khoá hỗ trợ, và câu hỏi nối tiếp chỉ tìm bằng tin chưa trả lời nên đôi khi thiếu ngữ cảnh; agent tự tra thêm được. Mỗi câu chiếm khoảng 0,02 đến 0,04, chênh lệch nhỏ hơn thế không nói lên gì.

Ollama chết thì chỉ dùng từ khoá và ghi log. Không tạo index HNSW: vài trăm đoạn thì quét hết vẫn nhanh và cho kết quả chính xác.

PostgreSQL là image tự build từ `postgres:18-alpine` cộng pgvector (`infra/postgres/Dockerfile`). Không đổi sang image `pgvector/pgvector` vì nó chạy Debian: khác libc thì thứ tự sắp xếp chữ khác, index chữ trên dữ liệu đang có sẽ hỏng ngầm.

## API

```ts
type DraftSource = { id: string; title: string; heading: string; body: string };

type Draft = {
  id: number;
  status: "pending" | "ready" | "handoff" | "failed";
  body: string | null;        // ready
  reason: "no_source" | "needs_account" | "complaint" | "other" | null; // handoff
  note: string | null;        // handoff: ghi chú cho nhân viên
  error: "quota" | "unavailable" | null; // failed
  sources: DraftSource[];     // ready; nội dung chụp lại lúc soạn
  createdAt: string;
};
```

- `GET /api/tickets/{id}/draft` → `200 { "draft": Draft | null }`. `null` khi ticket không `open`, chưa có nháp, nháp đã có `outcome`, hoặc trạng thái `off`/`canceled`.
- `POST /api/tickets/{id}/draft` → `202 { "draft": Draft | null }`: soạn lại ngay, không chờ 3 giây. Đang `pending` thì trả dòng đó. Ticket đã đóng hoặc đang chờ khách: `409 ticket_not_open`.
- `DELETE /api/tickets/{id}/draft?draftId=7` → `204`: bỏ nháp đó (`dismissed`), kể cả khi đang `pending`. Chỉ có tác dụng khi nó còn là nháp mới nhất, để không bỏ nhầm nháp mới hơn mà nhân viên chưa thấy; không có gì để bỏ vẫn `204`. Thiếu hoặc sai `draftId`: `400`.
- `POST /api/tickets/{id}/messages` nhận thêm `draftId` tuỳ chọn (số). Nháp hiện tại của ticket nhận `outcome`: trùng `draftId` và nội dung giống hệt sau khi trim → `sent`; trùng `draftId` nhưng khác nội dung → `edited`; còn lại → `ignored`. `draftId` lạ bị bỏ qua, không làm hỏng việc trả lời. Ghi `outcome` lỗi thì chỉ ghi log.

Soạn xong, lỗi, hoặc bỏ nháp đều gửi sự kiện `ticket.changed`. Giao diện tải lại nháp khi nhận sự kiện đó.

## Cấu hình

| Biến | Mặc định | |
|---|---|---|
| `GEMINI_API_KEY` | rỗng | Chỉ `assistant` nhận biến này |
| `GEMINI_MODEL` | `gemini-3.5-flash-lite` | |
| `AI_RPM` | `10` | |
| `EMBEDDINGS_URL` | `http://ollama:11434` | |
| `EMBEDDINGS_MODEL` | `bge-m3` | Phải cho vector 1024 chiều |

`ollama` nằm trong profile `ai` của compose, vì tải về vài GB. Bật bằng `COMPOSE_PROFILES=ai` trong `.env`. Không bật thì mọi thứ vẫn chạy, tìm kiếm chỉ dùng từ khoá. Mô hình được tải vào volume ở lần chạy đầu.

## Đánh giá

`backend/evals/questions.json` dùng để xem lỗi và chỉnh; `backend/evals/heldout.json` chỉ dùng để đo lại sau khi chỉnh, không chỉnh theo nó, để con số không bị "học tủ". Cùng cấu trúc:

```ts
type Question = {
  id: string;
  kind: "direct" | "paraphrase" | "no_accent" | "multi_turn" | "unanswerable" | "injection";
  messages: { from: "customer" | "agent"; body: string }[]; // tin cuối là của khách
  expect: "reply" | "hand_off";
  sources: string[];        // các đoạn chứa câu trả lời; rỗng khi hand_off
  mustInclude: string[][];  // mỗi nhóm phải có ít nhất một cách viết, không phân biệt hoa thường
  mustNotInclude: string[];
  topics: string[];         // các chủ đề chấp nhận được; câu nằm giữa hai chủ đề có hai giá trị
  urgent: boolean | null;   // null: tranh cãi được, không chấm
};
```

- `assistant eval retrieval`: không gọi Gemini. Với từng cách tìm (từ khoá, nghĩa, lai) in recall@1, @3, @5 và MRR, tổng và theo `kind`. Chỉ tính câu có `sources`; câu nhiều lượt dùng đúng cách ghép câu tìm của agent.
- `assistant eval answers [--limit n] [--out file]`: chạy agent thật. In tỉ lệ chọn đúng trả lời/chuyển người, đúng nguồn, đủ ý, không có điều cấm, đúng chủ đề, số câu gấp tìm ra và số câu báo gấp nhầm, số lượt gọi, token, p50/p95 thời gian, và liệt kê câu sai. Ghi từng kết quả ngay vào file để hết lượt giữa chừng thì chạy tiếp được. Hết lượt trong ngày thì dừng và nói rõ đã chạy bao nhiêu câu, không tính câu chưa chạy là sai.

Chấm bằng luật chứ không nhờ một mô hình khác chấm: lặp lại được, không tốn lượt gọi, và giải thích được vì sao một câu sai. Đổi lại, nó không đo được giọng văn.
