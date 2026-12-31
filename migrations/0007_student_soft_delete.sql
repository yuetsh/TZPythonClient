-- 学生软删除：删除学生只标记 deleted_at，不再物理删除，也不清除场次考生名单，
-- 以保留历史场次名单、提交记录、导出与上报所需的姓名/学校/班级信息；可在管理台恢复。
ALTER TABLE students ADD COLUMN deleted_at TEXT NOT NULL DEFAULT '';
