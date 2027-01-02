-- 试卷发布后内容不可修改，不再需要按版本匹配原卷答案。
ALTER TABLE exams DROP COLUMN center_updated_at;
ALTER TABLE exams DROP COLUMN center_paper_version;
