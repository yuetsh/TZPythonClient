-- 记录试卷来源：数据中心拉取的试卷不可修改；正确答案仅在考后从数据中心获取用于判分
ALTER TABLE exams ADD COLUMN source TEXT NOT NULL DEFAULT '';
ALTER TABLE exams ADD COLUMN center_paper_id TEXT NOT NULL DEFAULT '';
ALTER TABLE exams ADD COLUMN answers_ready INTEGER NOT NULL DEFAULT 0;
