-- 记录从数据中心拉取试卷时中心侧的更新时间，用于判断中心试卷是否有更新
ALTER TABLE exams ADD COLUMN center_updated_at TEXT NOT NULL DEFAULT '';
