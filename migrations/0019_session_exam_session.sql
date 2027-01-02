-- 学生会话绑定登录场次，避免旧令牌跨场次继续答题或绕过机位绑定。
ALTER TABLE sessions RENAME COLUMN exam_id TO exam_session_id;
