package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

const passwordCost = 10

// normalizePassword 将密码统一为小写，实现密码不区分大小写。
func normalizePassword(pw string) string {
	return strings.ToLower(pw)
}

func HashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(normalizePassword(pw)), passwordCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func CheckPassword(hash, pw string) bool {
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(normalizePassword(pw))) == nil {
		return true
	}
	// 兼容历史按原始大小写保存的密码哈希。
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

func RandomToken(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// CSRFForToken 由会话 token 派生 CSRF 值，前端在 X-CSRF-Token 头中携带。
func CSRFForToken(token string) string {
	sum := sha256.Sum256([]byte("tzpython-csrf:" + token))
	return hex.EncodeToString(sum[:16])
}

func NewUUID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b[0:4]) + "-" + hex.EncodeToString(b[4:6]) + "-" +
		hex.EncodeToString(b[6:8]) + "-" + hex.EncodeToString(b[8:10]) + "-" +
		hex.EncodeToString(b[10:16])
}

const passwordAlphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789"

// RandomPassword 生成 n 位随机密码（去掉了易混淆字符）。
func RandomPassword(n int) string {
	out := make([]byte, n)
	max := big.NewInt(int64(len(passwordAlphabet)))
	for i := range out {
		v, err := rand.Int(rand.Reader, max)
		if err != nil {
			panic(err)
		}
		out[i] = passwordAlphabet[v.Int64()]
	}
	return string(out)
}

// RandomTeacherPassword 生成任课老师默认密码：TA + 4 位数字。
func RandomTeacherPassword() string {
	max := big.NewInt(9000)
	v, err := rand.Int(rand.Reader, max)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("TA%04d", v.Int64()+1000)
}
