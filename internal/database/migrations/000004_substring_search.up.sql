CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE INDEX captures_text_content_trgm_idx ON captures USING gin (text_content gin_trgm_ops);
CREATE INDEX captures_url_trgm_idx ON captures USING gin (url gin_trgm_ops);
CREATE INDEX file_extractions_content_trgm_idx ON file_extractions USING gin (content gin_trgm_ops);
