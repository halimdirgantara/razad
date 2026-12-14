ALTER TABLE domains ADD COLUMN verification_token TEXT NOT NULL DEFAULT '';
UPDATE domains SET verification_token = lower(hex(randomblob(16))) WHERE verification_token = '';
