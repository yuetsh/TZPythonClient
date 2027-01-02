-- 场次：同一试卷可按机房、时间、考生名单安排多场考试
CREATE TABLE IF NOT EXISTS exam_sessions (
  id TEXT PRIMARY KEY,
  exam_id TEXT NOT NULL,
  room_id TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL DEFAULT '',
  start_at TEXT NOT NULL,
  end_at TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'scheduled',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS exam_session_students (
  session_id TEXT NOT NULL,
  exam_no TEXT NOT NULL,
  PRIMARY KEY (session_id, exam_no)
);

CREATE INDEX IF NOT EXISTS idx_exam_sessions_exam ON exam_sessions(exam_id);
CREATE INDEX IF NOT EXISTS idx_exam_sessions_room ON exam_sessions(room_id);
CREATE INDEX IF NOT EXISTS idx_exam_session_students_exam_no ON exam_session_students(exam_no);

CREATE INDEX IF NOT EXISTS idx_submissions_session ON submissions(session_id);
