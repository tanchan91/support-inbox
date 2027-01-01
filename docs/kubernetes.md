# Kubernetes

Chạy cả hệ thống trên một cluster Kubernetes ngay trên máy, bằng [kind](https://kind.sigs.k8s.io): mỗi node là một container Docker. Dùng để học và tập, không phải cách chạy hằng ngày; Docker Compose vẫn là cách chạy chính vì nhanh và ít thứ hơn.

Cluster có dữ liệu riêng, cổng riêng và tên image riêng, nên chạy được cạnh bộ demo ở cổng 3000.

## Cách chạy

Cần Docker Desktop (có sẵn `kubectl`) và `kind` v0.33.0. File chạy của kind đặt ở `C:\Users\<tên>\bin\kind.exe` hoặc trong PATH; nơi khác thì đặt biến `KIND`.

```powershell
node k8s/up.mjs
```

Lệnh này build ba image, tạo cluster, nạp image vào cluster rồi triển khai theo thứ tự: database, migration, ứng dụng. Nó in ra từng lệnh đã chạy. Chạy lại là triển khai bản mới.

- Hộp thư: <http://localhost:3500>, tài khoản `agent@example.com` / `local-agent-password`
- Mailpit: <http://localhost:8525>

Nạp dữ liệu mẫu:

```powershell
$env:API_URL='http://localhost:3500'; node examples/seed-demo.mjs; Remove-Item Env:API_URL
```

Xoá sạch, kể cả dữ liệu:

```powershell
& "$HOME\bin\kind.exe" delete cluster --name support-inbox
```

Khởi động lại máy hay Docker Desktop thì cluster và dữ liệu vẫn còn. Cluster chiếm khoảng 1,8 GB RAM khi rảnh.

**Nháp AI** mặc định tắt. Muốn bật thì tự tạo Secret rồi khởi động lại `assistant`. Key không bao giờ nằm trong repo, và chỉ gửi dữ liệu giả:

```powershell
kubectl create secret generic gemini --from-literal=GEMINI_API_KEY=<key của bạn>
```

```powershell
kubectl rollout restart deploy/assistant
```

## Có gì trong `k8s/`

| Chỗ | Nội dung |
|---|---|
| `cluster.yaml` | Một node, và hai cổng mở ra `127.0.0.1` |
| `config/` | ConfigMap và Secret dùng chung |
| `data/` | PostgreSQL, MongoDB, RabbitMQ (StatefulSet); Redis, Mailpit (Deployment) |
| `migrate/` | Job đổi schema, chạy một lần mỗi lần triển khai |
| `app/` | Năm tiến trình Go và nginx (Deployment). `go-process.yaml` là phần chung |
| `up.mjs`, `watch.mjs` | Triển khai; đo xem khách có thấy lỗi không |

Những thứ của Compose tương ứng với gì:

| Compose | Kubernetes | Khác ở đâu |
|---|---|---|
| `services` | Deployment + Service | Deployment lo chạy bao nhiêu bản. Service cho chúng một địa chỉ chung |
| `healthcheck` | ba loại probe | Compose chỉ đánh dấu `unhealthy`. Kubernetes ngừng gửi request hoặc khởi động lại |
| `depends_on` | `up.mjs` chạy đúng thứ tự | Kubernetes không có `depends_on`: tiến trình phải tự chờ hoặc tự khởi động lại được |
| `environment` | ConfigMap, Secret | Tách khỏi manifest của tiến trình |
| `volumes` | PersistentVolumeClaim | Xin dung lượng, cluster tự cấp ổ đĩa |
| `--scale worker=3` | `replicas` | Kubernetes luôn giữ đúng số bản, kể cả khi một bản chết |

## Vì sao chọn như vậy

**kind thay vì Kubernetes của Docker Desktop hay minikube.** Tạo và xoá bằng một lệnh, cấu hình nằm trong repo, không đụng cài đặt của Docker đang chạy demo.

**Kustomize thay vì Helm.** Có sẵn trong `kubectl`, và manifest vẫn là YAML đọc được ngay. Helm đáng dùng khi cần đóng gói cho người khác cài với nhiều tuỳ chọn.

**Hai câu hỏi khác nhau cần hai probe khác nhau.** *Readiness* hỏi "gửi request cho pod này được chưa?" nên gọi `/readyz`, có kiểm tra database. *Liveness* hỏi "có phải khởi động lại không?" nên gọi `/healthz`, không kiểm tra gì bên ngoài. Nếu liveness cũng hỏi database thì database chết sẽ kéo theo mọi pod khởi động lại liên tục, và khởi động lại không sửa được database. *Startup* cho tiến trình tối đa 60 giây để khởi động trước khi hai probe kia bắt đầu, vì nó chờ database tới 30 giây.

**Cái giá của readiness hỏi database.** PostgreSQL chết thì mọi bản `api` cùng rời Service, nên kết nối mới nhận `502` của nginx thay vì lỗi JSON của `api`. Kết nối mà nginx đang giữ sẵn (`keepalive`) vẫn tới pod cũ: rời Service chỉ chặn kết nối *mới*. Chấp nhận vì không có database thì `api` cũng không làm được gì, và rollout cần biết bản mới có nối được database không.

**`maxUnavailable: 0`, `maxSurge: 1`.** Khi triển khai, pod mới phải sẵn sàng rồi pod cũ mới dừng. Bản hỏng thì không bao giờ sẵn sàng, nên bản cũ cứ thế phục vụ tiếp.

**`preStop: sleep 5`.** Khi dừng pod, Kubernetes gửi SIGTERM và gỡ pod khỏi Service *cùng lúc*, không chờ nhau. Trong khoảnh khắc đó request vẫn tới. Ngủ 5 giây trước khi tắt để request mới thôi đến, rồi tiến trình Go làm nốt request đang dở. Đo một lần với 20 client gọi liên tục trong lúc thay pod `api`: có `preStop` thì 24.182 request không lỗi cái nào, bỏ đi thì 21 trong 23.647 request lỗi. `worker`, `sender` và `assistant` không cần vì không ai gọi chúng.

**Migration là Job, không phải init container.** `api` có hai bản; init container sẽ chạy migration hai lần cùng lúc. Job chạy một lần, hỏng thì `up.mjs` dừng trước khi đụng tới bản đang chạy. Hệ quả: trong lúc rollout, bản cũ chạy với schema mới, nên migration phải tương thích ngược (thêm cột trước, xoá cột ở lần sau).

**StatefulSet cho database và RabbitMQ.** Pod được giữ tên và ổ đĩa của nó sau khi khởi động lại. RabbitMQ lưu dữ liệu theo tên máy, nên tên đổi là mở ra một kho trống. Tăng `replicas` không tạo ra bản sao dữ liệu: đó sẽ là hai database rỗng độc lập. Khi chạy thật nên dùng database có người quản lý (managed), hoặc operator.

**Secret tách theo mục đích.** `intake` không nhận được địa chỉ database, và chỉ `assistant` nhận key Gemini. Secret chỉ là base64, **không phải mã hoá**; các giá trị trong repo là giá trị chỉ dùng trên máy, giống `compose.yaml`. Chạy thật thì lấy từ kho bí mật bên ngoài (External Secrets, Sealed Secrets).

**Đổi cấu hình là tự rollout.** Kustomize gắn mã băm của nội dung vào tên ConfigMap và Secret. Giá trị đổi thì tên đổi, Deployment trỏ tới tên mới nên thay pod. Không có nó, pod cũ giữ giá trị cũ cho tới khi ai đó nhớ khởi động lại.

**nginx dùng file upstream khác.** Trong Compose, nginx phải hỏi lại DNS vì mỗi container có địa chỉ riêng. Trong cluster, Service có một địa chỉ cố định và tự chia kết nối cho các pod. `resolver 127.0.0.11` cũng là DNS của riêng Docker. Vì vậy phần này tách ra `nginx-upstreams.conf` để thay được.

**Giới hạn RAM nhưng không giới hạn CPU.** Vượt RAM thì pod bị giết (`OOMKilled`), nhờ vậy một tiến trình rò rỉ không kéo sập database cùng máy. Giới hạn CPU thì làm chậm tiến trình cả khi máy đang rảnh. `requests` là phần scheduler dùng để chọn node.

**Pod chạy với ít quyền nhất.** Không root, hệ thống file chỉ đọc, bỏ mọi capability, và không gắn token gọi API của Kubernetes vì không tiến trình nào cần.

**NodePort, chưa có Ingress.** nginx của dự án đã làm việc chia đường dẫn. Trên cloud, thêm Ingress hoặc Gateway ở phía trước để lo tên miền và TLS.

## Tự thử

Mở hai cửa sổ PowerShell ở thư mục gốc. `up.mjs` đã đặt namespace mặc định nên các lệnh không cần `-n`. Cửa sổ thứ hai chạy lệnh đo, mỗi lần một phút:

```powershell
node k8s/watch.mjs
```

### 1. Pod chết thì sao

```powershell
kubectl get pods
```

```powershell
kubectl delete pod -l app=api --wait=false
```

Cả hai pod `api` bị xoá, và hai pod mới chạy sau khoảng 3 giây. `watch.mjs` không thấy lỗi nào, vì pod cũ còn phục vụ thêm 5 giây nhờ `preStop`. Máy chết đột ngột thì không êm như vậy.

*Nên trả lời được: ai tạo lại pod?* Deployment quản lý một ReplicaSet, và ReplicaSet liên tục so số pod đang có với số pod mong muốn.

### 2. Database chết: readiness khác liveness

```powershell
kubectl scale statefulset/postgres --replicas=0
```

```powershell
kubectl get pods
```

Sau khoảng 20 giây, mọi tiến trình cần PostgreSQL là `0/1` nhưng cột `RESTARTS` không tăng. `intake` vẫn `1/1`: gửi tin vào vẫn được nhận.

```powershell
curl.exe -i -X POST http://localhost:3500/api/inbound/messages -H "Content-Type: application/json" -H "X-Inbound-Token: local-inbound-token" --data-binary "@examples/inbound.json"
```

Trả `202`. Worker chưa ghi được nên tin nằm chờ trong một queue `inbound.retry.*`. Bật lại database, pod tự sẵn sàng trở lại sau vài giây, và tin hiện trong hộp thư khi hết giờ chờ thử lại:

```powershell
kubectl scale statefulset/postgres --replicas=1
```

*Nên trả lời được: nếu liveness cũng gọi `/readyz` thì chuyện gì xảy ra?*

### 3. Rollout và quay lại

Tạo một image thứ hai (cùng mã nguồn, chỉ khác tên) rồi đổi `api` sang nó trong lúc `watch.mjs` đang chạy. Kết quả mong đợi là 0 lỗi:

```powershell
node k8s/up.mjs image v2
```

```powershell
kubectl set image deploy/api app=support-inbox-k8s-backend:v2
```

```powershell
kubectl rollout status deploy/api
```

Giờ triển khai một bản không tồn tại:

```powershell
kubectl set image deploy/api app=support-inbox-k8s-backend:v99
```

Pod mới báo `ErrImageNeverPull`, hai pod cũ vẫn phục vụ. Xem lịch sử rồi quay lại:

```powershell
kubectl rollout history deploy/api
```

```powershell
kubectl rollout undo deploy/api
```

`kubectl` cảnh báo rằng `undo` không sửa manifest: cluster giờ khác với file trong git, và lần `apply` sau sẽ đưa nó về đúng file. Chạy thật thì nên quay lại bằng cách sửa git rồi triển khai lại.

*Nên trả lời được: `undo` có quay lại schema cũ không?* Không. Vì vậy migration phải tương thích ngược.

### 4. Tăng số bản

```powershell
kubectl scale deploy/worker --replicas=4
```

```powershell
kubectl exec rabbitmq-0 -- rabbitmqctl -q list_queues name messages consumers
```

`inbound.messages` có 4 consumer, mỗi worker một. RabbitMQ chia tin cho chúng, không cần Service.

*Nên trả lời được: khi nào tăng `worker`, khi nào tăng `api`?* Tin dồn trong queue thì tăng `worker`. API chậm vì hết CPU thì tăng `api`. Nếu PostgreSQL mới là chỗ nghẽn thì tăng cái nào cũng không giúp, thậm chí tốn thêm kết nối.

Tập xong, `node k8s/up.mjs` đưa mọi thứ về đúng như trong manifest.

### Khi có gì đó không chạy

```powershell
kubectl describe pod <tên pod>
```

```powershell
kubectl logs deploy/api --previous
```

`describe` cho biết vì sao pod chưa chạy được (phần Events ở cuối). `--previous` là log của lần chạy trước khi bị khởi động lại.

## Giới hạn đã biết

- **Một node.** Node chết là mất hết. Chưa thử `drain`, PodDisruptionBudget hay chia pod ra nhiều node.
- **Chưa tự động tăng số bản.** HorizontalPodAutoscaler cần thêm metrics-server. Với `worker` thì CPU là thước đo sai: nên tăng theo độ dài queue, ví dụ bằng KEDA.
- **Chưa có NetworkPolicy.** Mọi pod trong cluster gọi được MongoDB, vốn không có mật khẩu.
- Chưa mang Ollama, Prometheus và Grafana sang: trong cluster, tìm tài liệu chỉ dùng từ khoá.
- Chưa có backup cho các volume, và chưa deploy lên cloud.
