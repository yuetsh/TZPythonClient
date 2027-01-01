-- 成绩独立版本号：成绩变化时递增并重置待上报状态，上报成功仅确认对应版本
ALTER TABLE submissions ADD COLUMN score_version INTEGER NOT NULL DEFAULT 1;
ALTER TABLE submissions ADD COLUMN synced_version INTEGER NOT NULL DEFAULT 0;
UPDATE submissions SET synced_version = 1 WHERE synced = 1;
