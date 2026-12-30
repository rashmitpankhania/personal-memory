ALTER TABLE captures DROP CONSTRAINT captures_source_check;
ALTER TABLE captures ADD CONSTRAINT captures_source_check
    CHECK (source IN ('ios_share', 'web', 'api')) NOT VALID;
