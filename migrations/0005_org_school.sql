-- 班级/机房归属学校；同校机器只管理本校班级与机房
CREATE TABLE classes_new (
  id TEXT PRIMARY KEY,
  school TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL,
  sort_order INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(school, name)
);

INSERT INTO classes_new(id, school, name, sort_order, created_at, updated_at)
SELECT c.id,
  COALESCE(
    (SELECT st.school FROM students st WHERE st.class_id = c.id AND st.school <> '' GROUP BY st.school ORDER BY COUNT(*) DESC, st.school LIMIT 1),
    (SELECT value FROM settings WHERE key = 'school' AND value <> ''),
    ''
  ),
  c.name, c.sort_order, c.created_at, c.updated_at
FROM classes c;

DROP TABLE classes;
ALTER TABLE classes_new RENAME TO classes;
CREATE INDEX IF NOT EXISTS idx_classes_school ON classes(school);

CREATE TABLE rooms_new (
  id TEXT PRIMARY KEY,
  school TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  sort_order INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(school, name)
);

INSERT INTO rooms_new(id, school, name, note, sort_order, created_at, updated_at)
SELECT r.id,
  COALESCE(
    (SELECT st.school FROM students st WHERE st.room_id = r.id AND st.school <> '' GROUP BY st.school ORDER BY COUNT(*) DESC, st.school LIMIT 1),
    (SELECT value FROM settings WHERE key = 'school' AND value <> ''),
    ''
  ),
  r.name, r.note, r.sort_order, r.created_at, r.updated_at
FROM rooms r;

DROP TABLE rooms;
ALTER TABLE rooms_new RENAME TO rooms;
CREATE INDEX IF NOT EXISTS idx_rooms_school ON rooms(school);

-- 学生未填写学校时归入本机学校
UPDATE students SET school = (SELECT value FROM settings WHERE key = 'school' AND value <> '')
WHERE school = '' AND COALESCE((SELECT value FROM settings WHERE key = 'school' AND value <> ''), '') <> '';
