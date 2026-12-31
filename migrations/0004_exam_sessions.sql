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

-- 为已有的开考/结束考试生成默认场次
INSERT OR IGNORE INTO exam_sessions(id, exam_id, room_id, name, start_at, end_at, status, created_at, updated_at)
SELECT 's_' || e.id, e.id, e.room_id, '默认场次',
  COALESCE(NULLIF(e.start_at, ''), e.updated_at),
  COALESCE(NULLIF(e.end_at, ''), e.updated_at),
  CASE WHEN e.status = 'ended' THEN 'ended' ELSE 'scheduled' END,
  COALESCE(NULLIF(e.start_at, ''), e.updated_at), e.updated_at
FROM exams e
WHERE e.status IN ('running', 'ended') OR COALESCE(e.start_at, '') <> '' OR COALESCE(e.end_at, '') <> ''
   OR EXISTS (SELECT 1 FROM submissions s WHERE s.exam_id = e.id);

-- 默认场次的考生名单：原先按机房（不限机房则全部）的启用学生
INSERT OR IGNORE INTO exam_session_students(session_id, exam_no)
SELECT es.id, st.exam_no
FROM exam_sessions es
JOIN exams e ON e.id = es.exam_id
JOIN students st ON st.status = 'active' AND (e.room_id = '' OR st.room_id = e.room_id)
WHERE es.id = 's_' || e.id;

-- 提交记录按场次区分：重建 submissions，唯一键改为 (session_id, exam_no)
CREATE TABLE IF NOT EXISTS submissions_new (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id TEXT NOT NULL DEFAULT '',
  exam_id TEXT NOT NULL,
  exam_no TEXT NOT NULL,
  answers_json TEXT NOT NULL DEFAULT '{}',
  status TEXT NOT NULL DEFAULT 'draft',
  grading_status TEXT NOT NULL DEFAULT 'none',
  total_score REAL,
  objective_score REAL,
  program_score REAL,
  revision INTEGER NOT NULL DEFAULT 0,
  client_uuid TEXT NOT NULL DEFAULT '',
  started_at TEXT,
  submitted_at TEXT,
  ip TEXT NOT NULL DEFAULT '',
  ua TEXT NOT NULL DEFAULT '',
  synced INTEGER NOT NULL DEFAULT 0,
  sync_error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(session_id, exam_no)
);

INSERT INTO submissions_new(id, session_id, exam_id, exam_no, answers_json, status, grading_status, total_score, objective_score, program_score, revision, client_uuid, started_at, submitted_at, ip, ua, synced, sync_error, created_at, updated_at)
SELECT s.id,
  COALESCE((SELECT es.id FROM exam_sessions es WHERE es.exam_id = s.exam_id ORDER BY es.id LIMIT 1), 'legacy_' || s.exam_id),
  s.exam_id, s.exam_no, s.answers_json, s.status, s.grading_status, s.total_score, s.objective_score, s.program_score,
  s.revision, s.client_uuid, s.started_at, s.submitted_at, s.ip, s.ua, s.synced, s.sync_error, s.created_at, s.updated_at
FROM submissions s;

DROP TABLE submissions;
ALTER TABLE submissions_new RENAME TO submissions;
CREATE INDEX IF NOT EXISTS idx_submissions_exam ON submissions(exam_id);
CREATE INDEX IF NOT EXISTS idx_submissions_session ON submissions(session_id);
CREATE INDEX IF NOT EXISTS idx_submissions_synced ON submissions(synced);
