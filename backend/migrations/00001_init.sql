-- +goose Up
CREATE TABLE users (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email         TEXT        NOT NULL UNIQUE CHECK (email = lower(email)),
    name          TEXT        NOT NULL,
    password_hash TEXT        NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE tickets (
    id                   BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    channel              TEXT        NOT NULL,
    customer_email       TEXT        NOT NULL CHECK (customer_email = lower(customer_email)),
    customer_name        TEXT        NOT NULL,
    subject              TEXT        NOT NULL,
    status               TEXT        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'pending', 'closed')),
    last_message_preview TEXT        NOT NULL DEFAULT '',
    last_message_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Mỗi khách chỉ có một ticket chưa đóng trên mỗi kênh. Ràng buộc nằm ở database
-- để hai tin đến cùng lúc không tạo ra hai ticket.
CREATE UNIQUE INDEX tickets_one_active_per_customer
    ON tickets (channel, customer_email)
    WHERE status <> 'closed';

-- Phục vụ danh sách ticket phân trang bằng cursor, có và không lọc trạng thái.
CREATE INDEX tickets_recent ON tickets (last_message_at DESC, id DESC);
CREATE INDEX tickets_status_recent ON tickets (status, last_message_at DESC, id DESC);

-- +goose Down
DROP TABLE tickets;
DROP TABLE users;
