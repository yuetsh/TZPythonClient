-- 由历史迁移合并而成的当前完整表结构。新库启动时执行本文件即可完成初始化。

CREATE TABLE IF NOT EXISTS admins (
  username      TEXT PRIMARY KEY,
  password_hash TEXT NOT NULL,
  must_change   INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS sessions (
  token           TEXT PRIMARY KEY,
  kind            TEXT NOT NULL,
  subject         TEXT NOT NULL,
  exam_session_id TEXT NOT NULL DEFAULT '',
  expires_at      TEXT NOT NULL,
  created_at      TEXT NOT NULL,
  last_seen_at    TEXT NOT NULL DEFAULT '',
  UNIQUE (kind, subject)
);

CREATE TABLE IF NOT EXISTS settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS audit_logs (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  actor      TEXT NOT NULL,
  action     TEXT NOT NULL,
  detail     TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS login_attempts (
  key          TEXT PRIMARY KEY,
  fail_count   INTEGER NOT NULL DEFAULT 0,
  window_start TEXT NOT NULL,
  locked_until TEXT
);

CREATE TABLE IF NOT EXISTS students (
  exam_no    TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  class_id   TEXT NOT NULL DEFAULT '',
  room_id    TEXT NOT NULL DEFAULT '',
  status     TEXT NOT NULL DEFAULT 'active',
  updated_at TEXT NOT NULL,
  school     TEXT NOT NULL DEFAULT '',
  deleted_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS classes (
  id         TEXT PRIMARY KEY,
  school     TEXT NOT NULL DEFAULT '',
  name       TEXT NOT NULL,
  sort_order INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(school, name)
);

CREATE TABLE IF NOT EXISTS rooms (
  id         TEXT PRIMARY KEY,
  school     TEXT NOT NULL DEFAULT '',
  name       TEXT NOT NULL,
  note       TEXT NOT NULL DEFAULT '',
  sort_order INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(school, name)
);

CREATE TABLE IF NOT EXISTS exams (
  id              TEXT PRIMARY KEY,
  title           TEXT NOT NULL,
  duration_min    INTEGER NOT NULL DEFAULT 60,
  paper_json      TEXT NOT NULL,
  status          TEXT NOT NULL DEFAULT 'unscheduled',
  start_at        TEXT,
  end_at          TEXT,
  room_id         TEXT NOT NULL DEFAULT '',
  updated_at      TEXT NOT NULL,
  source          TEXT NOT NULL DEFAULT '',
  center_paper_id TEXT NOT NULL DEFAULT '',
  answers_ready   INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS exam_sessions (
  id         TEXT PRIMARY KEY,
  exam_id    TEXT NOT NULL,
  room_id    TEXT NOT NULL DEFAULT '',
  name       TEXT NOT NULL DEFAULT '',
  start_at   TEXT NOT NULL,
  end_at     TEXT NOT NULL,
  status     TEXT NOT NULL DEFAULT 'scheduled',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS exam_session_students (
  session_id TEXT NOT NULL,
  exam_no    TEXT NOT NULL,
  PRIMARY KEY (session_id, exam_no)
);

CREATE TABLE IF NOT EXISTS submissions (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id     TEXT NOT NULL DEFAULT '',
  exam_id        TEXT NOT NULL,
  exam_no        TEXT NOT NULL,
  answers_json   TEXT NOT NULL DEFAULT '{}',
  status         TEXT NOT NULL DEFAULT 'draft',
  grading_status TEXT NOT NULL DEFAULT 'none',
  total_score    REAL,
  objective_score REAL,
  program_score  REAL,
  revision       INTEGER NOT NULL DEFAULT 0,
  client_uuid    TEXT NOT NULL DEFAULT '',
  started_at     TEXT,
  submitted_at   TEXT,
  ip             TEXT NOT NULL DEFAULT '',
  ua             TEXT NOT NULL DEFAULT '',
  synced         INTEGER NOT NULL DEFAULT 0,
  sync_error     TEXT NOT NULL DEFAULT '',
  created_at     TEXT NOT NULL,
  updated_at     TEXT NOT NULL,
  score_version  INTEGER NOT NULL DEFAULT 1,
  synced_version INTEGER NOT NULL DEFAULT 0,
  draft_seq      INTEGER NOT NULL DEFAULT 0,
  UNIQUE(session_id, exam_no)
);

CREATE TABLE IF NOT EXISTS submission_scores (
  submission_id INTEGER NOT NULL,
  question_id   TEXT NOT NULL,
  qtype         TEXT NOT NULL,
  max_score     REAL NOT NULL,
  score         REAL,
  status        TEXT NOT NULL,
  source        TEXT NOT NULL DEFAULT '',
  comment       TEXT NOT NULL DEFAULT '',
  run_status    TEXT NOT NULL DEFAULT '',
  updated_at    TEXT NOT NULL,
  PRIMARY KEY (submission_id, question_id)
);

CREATE TABLE IF NOT EXISTS program_runs (
  submission_id INTEGER NOT NULL,
  question_id   TEXT NOT NULL,
  run_status    TEXT NOT NULL,
  exit_code     INTEGER,
  stdout        TEXT NOT NULL DEFAULT '',
  stderr        TEXT NOT NULL DEFAULT '',
  duration_ms   INTEGER NOT NULL DEFAULT 0,
  ran_at        TEXT NOT NULL,
  PRIMARY KEY (submission_id, question_id)
);

CREATE TABLE IF NOT EXISTS student_login_bindings (
  session_id TEXT NOT NULL,
  exam_no    TEXT NOT NULL,
  ip         TEXT NOT NULL,
  bound_at   TEXT NOT NULL,
  PRIMARY KEY (session_id, exam_no)
);

CREATE TABLE IF NOT EXISTS student_login_events (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id TEXT NOT NULL DEFAULT '',
  exam_no    TEXT NOT NULL DEFAULT '',
  ip         TEXT NOT NULL DEFAULT '',
  ua         TEXT NOT NULL DEFAULT '',
  result     TEXT NOT NULL,
  reason     TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS uploads (
  id         TEXT PRIMARY KEY,
  filename   TEXT NOT NULL,
  mime       TEXT NOT NULL,
  size       INTEGER NOT NULL,
  path       TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS report_logs (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  kind       TEXT NOT NULL,
  payload_id TEXT NOT NULL DEFAULT '',
  count      INTEGER NOT NULL DEFAULT 0,
  status     TEXT NOT NULL,
  error      TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_students_class ON students(class_id);
CREATE INDEX IF NOT EXISTS idx_students_room ON students(room_id);
CREATE INDEX IF NOT EXISTS idx_classes_school ON classes(school);
CREATE INDEX IF NOT EXISTS idx_rooms_school ON rooms(school);
CREATE INDEX IF NOT EXISTS idx_submissions_exam ON submissions(exam_id);
CREATE INDEX IF NOT EXISTS idx_submissions_session ON submissions(session_id);
CREATE INDEX IF NOT EXISTS idx_submissions_synced ON submissions(synced);
CREATE INDEX IF NOT EXISTS idx_exam_sessions_exam ON exam_sessions(exam_id);
CREATE INDEX IF NOT EXISTS idx_exam_sessions_room ON exam_sessions(room_id);
CREATE INDEX IF NOT EXISTS idx_exam_session_students_exam_no ON exam_session_students(exam_no);
CREATE INDEX IF NOT EXISTS idx_pending_runs ON submission_scores(submission_id, question_id) WHERE status='pending_run';
CREATE INDEX IF NOT EXISTS idx_student_login_events_session ON student_login_events(session_id, created_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_student_login_bindings_ip ON student_login_bindings(session_id, ip) WHERE ip <> '';
CREATE UNIQUE INDEX IF NOT EXISTS uq_exams_center_paper ON exams(center_paper_id) WHERE source='center' AND center_paper_id<>'';
