package service

import (
	"strings"

	"tzpython/internal/auth"
)

// studentPasswordHash 生成学生密码哈希。
// 默认密码（密码等于准考证号）不计算 bcrypt，以空字符串作为标记，登录时直接比对准考证号；
// 自定义密码仍使用 bcrypt 哈希保存。
func studentPasswordHash(examNo, pw string) (string, error) {
	if pw == strings.TrimSpace(examNo) {
		return "", nil
	}
	return auth.HashPassword(pw)
}

// verifyStudentPassword 校验学生登录密码，兼容历史 bcrypt 哈希与默认密码空标记。
func verifyStudentPassword(examNo, hash, pw string) bool {
	if hash == "" {
		return pw == strings.TrimSpace(examNo)
	}
	return auth.CheckPassword(hash, pw)
}
