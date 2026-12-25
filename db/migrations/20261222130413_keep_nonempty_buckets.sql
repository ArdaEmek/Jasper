-- migrate:up
ALTER TABLE objects
DROP CONSTRAINT objects_bucket_id_fkey,
    ADD CONSTRAINT objects_bucket_id_fkey FOREIGN KEY (bucket_id) REFERENCES buckets (id);
ALTER TABLE multipart_uploads
DROP CONSTRAINT multipart_uploads_bucket_name_fkey,
    ADD CONSTRAINT multipart_uploads_bucket_name_fkey FOREIGN KEY (bucket_name) REFERENCES buckets (name);

-- migrate:down
ALTER TABLE objects
DROP CONSTRAINT objects_bucket_id_fkey,
    ADD CONSTRAINT objects_bucket_id_fkey FOREIGN KEY (bucket_id) REFERENCES buckets (id) ON DELETE CASCADE;
ALTER TABLE multipart_uploads
DROP CONSTRAINT multipart_uploads_bucket_name_fkey,
    ADD CONSTRAINT multipart_uploads_bucket_name_fkey FOREIGN KEY (bucket_name) REFERENCES buckets (name) ON DELETE CASCADE;



