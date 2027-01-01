//go:build windows

package judge

import (
	"os/exec"
	"syscall"
	"unsafe"
)

// Windows Job Object 上限：单进程内存 512MB、最多 16 个进程。
const (
	windowsMemLimitBytes    = 512 * 1024 * 1024
	windowsActiveProcessMax = 16

	jobObjectExtendedLimitInformation = 9
	jobObjectLimitActiveProcess       = 0x00000008
	jobObjectLimitProcessMemory       = 0x00000100
	jobObjectLimitKillOnJobClose      = 0x00002000

	processSetQuota     = 0x0100
	processTerminate    = 0x0001
	processQueryLimited = 0x1000
)

var (
	kernel32                    = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW        = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJob      = kernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject      = kernel32.NewProc("TerminateJobObject")
	procOpenProcess             = kernel32.NewProc("OpenProcess")
)

type jobObjectBasicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobObjectExtendedLimitInformationStruct struct {
	BasicLimitInformation jobObjectBasicLimitInformation
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

// buildPythonCommand 使用 -I 隔离模式启动 Python，并由调用方在启动后挂入 Job Object。
func buildPythonCommand(python, mainPy string, timeoutMS int) *exec.Cmd {
	cmd := exec.Command(python, "-I", "-B", mainPy)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd
}

type procSandbox struct {
	job syscall.Handle
	pid int
}

func attachSandbox(cmd *exec.Cmd) *procSandbox {
	sb := &procSandbox{}
	if cmd.Process == nil {
		return sb
	}
	sb.pid = cmd.Process.Pid
	job, _, _ := procCreateJobObjectW.Call(0, 0)
	if job == 0 {
		return sb
	}
	var info jobObjectExtendedLimitInformationStruct
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose | jobObjectLimitProcessMemory | jobObjectLimitActiveProcess
	info.BasicLimitInformation.ActiveProcessLimit = windowsActiveProcessMax
	info.ProcessMemoryLimit = windowsMemLimitBytes
	ok, _, _ := procSetInformationJobObject.Call(
		job,
		jobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if ok == 0 {
		syscall.CloseHandle(syscall.Handle(job))
		return sb
	}
	h, _, _ := procOpenProcess.Call(processSetQuota|processTerminate|processQueryLimited, 0, uintptr(uint32(cmd.Process.Pid)))
	if h == 0 {
		syscall.CloseHandle(syscall.Handle(job))
		return sb
	}
	assigned, _, _ := procAssignProcessToJob.Call(job, h)
	syscall.CloseHandle(syscall.Handle(h))
	if assigned == 0 {
		syscall.CloseHandle(syscall.Handle(job))
		return sb
	}
	sb.job = syscall.Handle(job)
	return sb
}

// Kill 终止 Job 内的全部进程；Job 不可用时回退为终止主进程。
func (s *procSandbox) Kill() {
	if s.job != 0 {
		procTerminateJobObject.Call(uintptr(s.job), 1)
		return
	}
	if s.pid > 0 {
		if p, err := syscall.OpenProcess(processTerminate, false, uint32(s.pid)); err == nil {
			_ = syscall.TerminateProcess(p, 1)
			syscall.CloseHandle(p)
		}
	}
}

// Close 关闭 Job 句柄：KILL_ON_JOB_CLOSE 会清掉残留子进程。
func (s *procSandbox) Close() {
	if s.job != 0 {
		syscall.CloseHandle(s.job)
		s.job = 0
	}
}
