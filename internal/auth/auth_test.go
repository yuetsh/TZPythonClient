package auth

import (
	"regexp"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestRandomTeacherPassword(t *testing.T) {
	re := regexp.MustCompile(`^TA[0-9]{4}$`)
	for i := 0; i < 200; i++ {
		pw := RandomTeacherPassword()
		if !re.MatchString(pw) {
			t.Fatalf("teacher password %q does not match TA+4 digits", pw)
		}
	}
}

func TestPasswordCaseInsensitive(t *testing.T) {
	hash, err := HashPassword("TA1234")
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{"TA1234", "ta1234", "Ta1234", "tA1234"} {
		if !CheckPassword(hash, in) {
			t.Fatalf("expected %q to match", in)
		}
	}
	if CheckPassword(hash, "TA1235") {
		t.Fatal("wrong password should not match")
	}
}

func TestPasswordLegacyHashStillWorks(t *testing.T) {
	b, err := bcrypt.GenerateFromPassword([]byte("LegacyAb12"), passwordCost)
	if err != nil {
		t.Fatal(err)
	}
	legacy := string(b)
	if !CheckPassword(legacy, "LegacyAb12") {
		t.Fatal("exact legacy password should still match")
	}
}
