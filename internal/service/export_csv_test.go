package service

import "testing"

func TestCSVTextRow(t *testing.T) {
	got := csvTextRow([]string{"00123", "张三", "=1+1", " +1", "-1", "\t@name", "print(1)", ""})
	for i, want := range []string{"00123", "张三", "'=1+1", "' +1", "'-1", "'\t@name", "print(1)", ""} {
		if got[i] != want {
			t.Errorf("cell %d = %q, want %q", i, got[i], want)
		}
	}
}
