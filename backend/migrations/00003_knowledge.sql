-- +goose Up

-- The extensions live in public and are always referred to by schema, so that they work
-- for any search_path. The lock is there because two schemas of one database may migrate
-- at once (the tests do), and CREATE EXTENSION IF NOT EXISTS alone can then fail.
SELECT pg_advisory_xact_lock(hashtext('support-inbox:extensions'));
CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public;
CREATE EXTENSION IF NOT EXISTS unaccent WITH SCHEMA public;

-- unaccent() is only STABLE, because its dictionary is looked up through search_path, and a
-- generated column needs an IMMUTABLE function. Naming the dictionary removes that
-- dependency. NFC first: some keyboards send accents as separate characters.
CREATE FUNCTION kb_fold(value text) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT
    RETURN public.unaccent('public.unaccent'::regdictionary, normalize(value, NFC));

CREATE TABLE kb_chunks (
    id              TEXT PRIMARY KEY,
    title           TEXT NOT NULL,
    heading         TEXT NOT NULL,
    body            TEXT NOT NULL,
    content_hash    TEXT NOT NULL,
    embedding       public.vector(1024),
    embedding_model TEXT,
    search          tsvector NOT NULL GENERATED ALWAYS AS
        (to_tsvector('simple', kb_fold(title || ' ' || heading || ' ' || body))) STORED
);

-- +goose Down
DROP TABLE kb_chunks;
DROP FUNCTION kb_fold(text);
-- The extensions stay: other schemas of the database may be using them.
