ALTER TABLE captures
    ADD COLUMN search_vector tsvector GENERATED ALWAYS AS (
        to_tsvector('english', left(coalesce(text_content, '') || ' ' || coalesce(url, ''), 300000))
    ) STORED;

CREATE INDEX captures_search_vector_idx ON captures USING gin (search_vector);

CREATE TABLE file_extractions (
    id                 uuid PRIMARY KEY,
    blob_sha256        text NOT NULL REFERENCES blobs (sha256),
    extractor          text NOT NULL,
    extractor_version  integer NOT NULL,
    status             text NOT NULL CHECK (status IN ('succeeded', 'failed', 'unsupported')),
    content            text,
    truncated          boolean NOT NULL DEFAULT false,
    error              text,
    created_at         timestamptz NOT NULL DEFAULT now(),
    search_vector      tsvector GENERATED ALWAYS AS (
        to_tsvector('english', left(coalesce(content, ''), 300000))
    ) STORED,
    UNIQUE (blob_sha256, extractor, extractor_version)
);

CREATE INDEX file_extractions_blob_sha256_idx ON file_extractions (blob_sha256);
CREATE INDEX file_extractions_search_vector_idx ON file_extractions USING gin (search_vector);
