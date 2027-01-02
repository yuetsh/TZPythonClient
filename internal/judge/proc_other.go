//go:build !windows

package judge

import (
	"fmt"
	"os/exec"
	"syscall"
)

const (
	// 判题进程资源上限：内存 1GB、文件大小 2MB、打开文件数 64。
	// 这些限制由 /bin/sh 的 ulimit 在 exec Python 之前设置，属于内核级资源限制。
	sandboxMemLimitKB  = 1024 * 1024
	sandboxFileLimitKB = 2048
	sandboxOpenFiles   = 64
)

// buildPythonCommand 通过 sh 设置 rlimit 后 exec Python；使用 -I 隔离模式，
// 忽略 PYTHON* 环境变量、用户 site-packages，并阻止从工作目录导入非标准库模块。
func buildPythonCommand(python, mainPy string, timeoutMS int) *exec.Cmd {
	cpuSecs := timeoutMS / 1000
	if timeoutMS%1000 != 0 {
		cpuSecs++
	}
	if cpuSecs < 1 {
		cpuSecs = 1
	}
	cpuSecs++ // 留 1 秒余量，由墙钟超时负责精确终止
	script := fmt.Sprintf(
		`set -e; ulimit -c 0 2>/dev/null; ulimit -t %d 2>/dev/null; ulimit -v %d 2>/dev/null; ulimit -f %d 2>/dev/null; ulimit -n %d 2>/dev/null; exec "$@"`,
		cpuSecs, sandboxMemLimitKB, sandboxFileLimitKB, sandboxOpenFiles,
	)
	cmd := exec.Command("/bin/sh", "-c", script, "sh", python, "-I", "-B", "-X", "utf8", "-c", pythonLauncher, mainPy)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

type procSandbox struct {
	pid int
}

func attachSandbox(cmd *exec.Cmd) *procSandbox {
	if cmd.Process == nil {
		return nil
	}
	return &procSandbox{pid: cmd.Process.Pid}
}

// Kill 终止整个进程组，避免学生代码派生的子进程残留。
func (s *procSandbox) Kill() {
	if s.pid <= 0 {
		return
	}
	_ = syscall.Kill(-s.pid, syscall.SIGKILL)
}

func (s *procSandbox) Close() {}
