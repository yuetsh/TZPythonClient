CREATE INDEX idx_pending_runs ON submission_scores(submission_id, question_id) WHERE status='pending_run';
