-- 场次内学生登录机位绑定：同一场次一个考号只绑定一个 IP，一个 IP 只绑定一个考号。
CREATE TABLE IF NOT EXISTS student_login_bindings (
  session_id TEXT NOT NULL,
  exam_no TEXT NOT NULL,
  ip TEXT NOT NULL,
  bound_at TEXT NOT NULL,
  PRIMARY KEY (session_id, exam_no)
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_student_login_bindings_ip
  ON student_login_bindings(session_id, ip) WHERE ip <> '';

-- 学生登录审计：记录成功登录与被拒绝的尝试（含机位/IP 冲突），供监考查看。
CREATE TABLE IF NOT EXISTS student_login_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id TEXT NOT NULL DEFAULT '',
  exam_no TEXT NOT NULL DEFAULT '',
  ip TEXT NOT NULL DEFAULT '',
  ua TEXT NOT NULL DEFAULT '',
  result TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_student_login_events_session ON student_login_events(session_id, created_at);
