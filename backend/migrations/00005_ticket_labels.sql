-- +goose Up
-- What a ticket is about and whether it is urgent, see docs/ai.md. The *_by columns say
-- who decided, because the AI must not overwrite an agent's choice. NULL: nobody yet.
ALTER TABLE tickets
    ADD COLUMN topic     TEXT CHECK (topic IN ('shipping', 'returns', 'warranty', 'payment', 'product', 'custom_order', 'account', 'other')),
    ADD COLUMN topic_by  TEXT CHECK (topic_by IN ('ai', 'agent')),
    ADD COLUMN urgent    BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN urgent_by TEXT CHECK (urgent_by IN ('ai', 'agent')),
    ADD CONSTRAINT tickets_topic_has_author CHECK ((topic IS NULL) = (topic_by IS NULL));

-- The AI's own choice stays here after an agent corrects the ticket, to measure it.
ALTER TABLE ai_drafts
    ADD COLUMN topic  TEXT,
    ADD COLUMN urgent BOOLEAN;

-- +goose Down
ALTER TABLE ai_drafts DROP COLUMN topic, DROP COLUMN urgent;
ALTER TABLE tickets
    DROP CONSTRAINT tickets_topic_has_author,
    DROP COLUMN topic, DROP COLUMN topic_by, DROP COLUMN urgent, DROP COLUMN urgent_by;
