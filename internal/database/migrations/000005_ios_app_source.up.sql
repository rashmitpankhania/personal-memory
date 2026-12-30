ALTER TABLE captures DROP CONSTRAINT captures_source_check;
ALTER TABLE captures ADD CONSTRAINT captures_source_check
    CHECK (source IN ('ios_share', 'ios_app', 'web', 'api'));
