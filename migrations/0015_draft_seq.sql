-- 同一场次的多次草稿写入按发送顺序生效，避免延迟请求覆盖较新答案。
ALTER TABLE submissions ADD COLUMN draft_seq INTEGER NOT NULL DEFAULT 0;
