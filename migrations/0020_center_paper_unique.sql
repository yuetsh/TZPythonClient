-- 同一份数据中心试卷在本地只能存在一份，防止并发拉取生成重复试卷。
CREATE UNIQUE INDEX IF NOT EXISTS uq_exams_center_paper ON exams(center_paper_id)
  WHERE source='center' AND center_paper_id<>'';
