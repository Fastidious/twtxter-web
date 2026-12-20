-- Whether a person's feed names the pod's software and its version, in a
-- "# client" line.
ALTER TABLE users ADD COLUMN stamp_client INTEGER NOT NULL DEFAULT 1;
