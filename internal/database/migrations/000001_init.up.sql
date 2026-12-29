CREATE TABLE blobs (
    sha256      text PRIMARY KEY CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    size_bytes  bigint NOT NULL CHECK (size_bytes > 0),
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE captures (
    id               uuid PRIMARY KEY,
    source           text NOT NULL CHECK (source IN ('ios_share', 'web', 'api')),
    text_content     text,
    url              text,
    idempotency_key  text UNIQUE,
    captured_at      timestamptz NOT NULL,
    received_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE capture_files (
    id           uuid PRIMARY KEY,
    capture_id   uuid NOT NULL REFERENCES captures (id),
    position     integer NOT NULL CHECK (position >= 0),
    blob_sha256  text NOT NULL REFERENCES blobs (sha256),
    file_name    text NOT NULL,
    media_type   text NOT NULL,
    UNIQUE (capture_id, position)
);

CREATE INDEX capture_files_blob_sha256_idx ON capture_files (blob_sha256);
