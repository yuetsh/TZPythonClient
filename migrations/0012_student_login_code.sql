ALTER TABLE students ADD COLUMN login_code TEXT NOT NULL DEFAULT '';
UPDATE students SET login_code = lower(hex(randomblob(4))) WHERE login_code = '';
