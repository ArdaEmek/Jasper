-- migrate:up
ALTER TABLE objects
    ADD COLUMN content_encoding TEXT NOT NULL DEFAULT '',
    ADD COLUMN cache_control TEXT NOT NULL DEFAULT '';
ALTER TABLE multipart_uploads
    ADD COLUMN content_encoding TEXT NOT NULL DEFAULT '',
    ADD COLUMN cache_control TEXT NOT NULL DEFAULT '';

-- migrate:down
ALTER TABLE objects DROP COLUMN content_encoding, DROP COLUMN cache_control;
ALTER TABLE multipart_uploads DROP COLUMN content_encoding, DROP COLUMN cache_control;
