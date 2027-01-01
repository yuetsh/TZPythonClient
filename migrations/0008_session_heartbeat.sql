-- 学生会话心跳：记录最近一次活跃时间，用于判断学生是否仍在线（断网/关页/退出后不再显示作答中）
ALTER TABLE sessions ADD COLUMN last_seen_at TEXT NOT NULL DEFAULT '';
UPDATE sessions SET last_seen_at = created_at WHERE last_seen_at = '';
