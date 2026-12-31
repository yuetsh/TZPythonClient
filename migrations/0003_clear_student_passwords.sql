-- 学生登录改为姓名 + 准考证号校验，不再使用密码字段，清空历史密码哈希
UPDATE students SET password_hash = '';
