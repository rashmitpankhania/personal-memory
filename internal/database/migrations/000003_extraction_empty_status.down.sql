UPDATE file_extractions SET status = 'succeeded' WHERE status = 'empty';

ALTER TABLE file_extractions DROP CONSTRAINT file_extractions_status_check;
ALTER TABLE file_extractions ADD CONSTRAINT file_extractions_status_check
    CHECK (status IN ('succeeded', 'failed', 'unsupported'));
