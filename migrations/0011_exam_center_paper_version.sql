-- 记录数据中心下发的试卷内容版本号，确保考后答案与本地试卷内容严格一致
ALTER TABLE exams ADD COLUMN center_paper_version TEXT NOT NULL DEFAULT '';
