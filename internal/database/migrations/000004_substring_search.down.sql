DROP INDEX file_extractions_content_trgm_idx;
DROP INDEX captures_url_trgm_idx;
DROP INDEX captures_text_content_trgm_idx;
DROP EXTENSION IF EXISTS pg_trgm;
