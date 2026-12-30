-- 学生信息增加学校字段
ALTER TABLE students ADD COLUMN school TEXT NOT NULL DEFAULT '';
