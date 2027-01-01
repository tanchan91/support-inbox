-- +goose Up
-- customer_ref is who the customer is on that channel, see docs/channels.md. Every
-- existing ticket was identified by email, so that is its ref.
ALTER TABLE tickets ADD COLUMN customer_ref TEXT;
UPDATE tickets SET customer_ref = customer_email;
ALTER TABLE tickets ALTER COLUMN customer_ref SET NOT NULL;

-- The name stays the same because the code matches on it to report open_ticket_exists.
DROP INDEX tickets_one_active_per_customer;
CREATE UNIQUE INDEX tickets_one_active_per_customer
    ON tickets (channel, customer_ref)
    WHERE status <> 'closed';

-- +goose Down
DROP INDEX tickets_one_active_per_customer;

-- Two chat sessions may have typed the same email and both have an active ticket, which
-- the old index does not allow. Keep the newest one active and close the others.
UPDATE tickets SET status = 'closed'
WHERE status <> 'closed' AND id NOT IN (
    SELECT max(id) FROM tickets WHERE status <> 'closed' GROUP BY channel, customer_email
);

CREATE UNIQUE INDEX tickets_one_active_per_customer
    ON tickets (channel, customer_email)
    WHERE status <> 'closed';
ALTER TABLE tickets DROP COLUMN customer_ref;
