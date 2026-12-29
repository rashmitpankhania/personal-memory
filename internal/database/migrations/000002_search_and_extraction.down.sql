DROP TABLE file_extractions;
DROP INDEX captures_search_vector_idx;
ALTER TABLE captures DROP COLUMN search_vector;
