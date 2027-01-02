//go:build !windows

package judge

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestBrokenInterpreterIsNotStudentFailure(t *testing.T) {
	p := filepath.Join(t.TempDir(), "python")
	if err := os.WriteFile(p, []byte("#!/nonexistent/interpreter\n"), 0700); err != nil {
		t.Fatal(err)
	}
	res := RunPython(context.Background(), p, "print(1)", "", 1000)
	if !res.SystemError {
		t.Fatalf("interpreter startup failure graded: %+v", res)
	}
	if res := RunPython(context.Background(), testPython(t), "raise SystemExit(127)", "", 1000); res.SystemError || res.Status != "failed" {
		t.Fatalf("student exit classified as system error: %+v", res)
	}
}
