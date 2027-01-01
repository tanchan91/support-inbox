-- +goose Up
-- One row per drafting request, see docs/ai.md. Finished rows are kept to measure how
-- good the drafts were.
CREATE TABLE ai_drafts (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ticket_id     BIGINT      NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    message_at    TIMESTAMPTZ NOT NULL,
    status        TEXT        NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'ready', 'handoff', 'failed', 'off', 'canceled')),
    revision      INTEGER     NOT NULL DEFAULT 1,
    attempts      INTEGER     NOT NULL DEFAULT 0,
    run_after     TIMESTAMPTZ NOT NULL,
    body          TEXT,
    reason        TEXT CHECK (reason IN ('no_source', 'needs_account', 'complaint', 'other')),
    note          TEXT,
    sources       JSONB       NOT NULL DEFAULT '[]',
    error         TEXT CHECK (error IN ('quota', 'unavailable')),
    model         TEXT,
    model_calls   INTEGER     NOT NULL DEFAULT 0,
    input_tokens  INTEGER     NOT NULL DEFAULT 0,
    output_tokens INTEGER     NOT NULL DEFAULT 0,
    duration_ms   BIGINT      NOT NULL DEFAULT 0,
    outcome       TEXT CHECK (outcome IN ('sent', 'edited', 'dismissed', 'ignored', 'superseded')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at   TIMESTAMPTZ
);

-- A newer request replaces the waiting one instead of queuing behind it.
CREATE UNIQUE INDEX ai_drafts_one_pending ON ai_drafts (ticket_id) WHERE status = 'pending';
CREATE INDEX ai_drafts_ticket ON ai_drafts (ticket_id, id DESC);
CREATE INDEX ai_drafts_due ON ai_drafts (run_after) WHERE status = 'pending';

-- +goose Down
DROP TABLE ai_drafts;
