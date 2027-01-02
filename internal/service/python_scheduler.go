package service

import (
	"context"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// Python 沙箱并发上限按教师机逻辑 CPU 数调整，并受内存与 SQLite 单连接约束。
// 每个实例最多 64 MiB，上限 8 个可把最坏情况控制在约 512 MiB。
const (
	minPythonConcurrency = 2
	maxPythonConcurrency = 8
)

// pythonConcurrency 根据 CPU 数决定 Python 沙箱并发数。
// 环境变量 TZPYTHON_PYTHON_JOBS 仅供现场排障或按需覆盖。
func pythonConcurrency() int {
	n := runtime.NumCPU()
	if raw := strings.TrimSpace(os.Getenv("TZPYTHON_PYTHON_JOBS")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			n = v
		}
	}
	if n < minPythonConcurrency {
		n = minPythonConcurrency
	}
	if n > maxPythonConcurrency {
		n = maxPythonConcurrency
	}
	return n
}

// PythonRuntimeStatus 是管理台与学生端可见的 Python 执行队列快照。
type PythonRuntimeStatus struct {
	Capacity       int `json:"capacity"`
	Running        int `json:"running"`
	TrialRunning   int `json:"trial_running"`
	GradingRunning int `json:"grading_running"`
	Queued         int `json:"queued"`
	TrialQueued    int `json:"trial_queued"`
	GradingQueued  int `json:"grading_queued"`
}

type pythonTicket struct {
	owner   string
	trial   bool
	ready   chan struct{}
	granted bool
}

// pythonScheduler 统一调度学生试运行与后台判题。
// 两者共享 Python 并发名额；正式判题优先，并在容量大于 1 时为试运行保留一个名额，
// 避免集中判题期间学生端长时间无法试运行。
type pythonScheduler struct {
	mu      sync.Mutex
	cap     int
	running int

	trialRunning   int
	gradingRunning int
	trialQueue     []*pythonTicket
	gradingQueue   []*pythonTicket

	// trialRunningOwners 用于学生端查询自己的试运行是否已开始执行。
	trialRunningOwners map[string]bool
}

func newPythonScheduler(capacity int) *pythonScheduler {
	if capacity < 1 {
		capacity = 1
	}
	return &pythonScheduler{
		cap:                capacity,
		trialRunningOwners: map[string]bool{},
	}
}

func (q *pythonScheduler) capacity() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.cap
}

// acquire 申请一个执行名额。返回的 ticket 必须交还 release。
// trial=true 表示学生试运行，会记录 owner 供排队状态查询。
func (q *pythonScheduler) acquire(ctx context.Context, trial bool, owner string) (*pythonTicket, bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	q.mu.Lock()
	if q.running < q.cap && len(q.gradingQueue) == 0 && len(q.trialQueue) == 0 {
		t := &pythonTicket{owner: owner, trial: trial, granted: true}
		q.startLocked(t)
		q.mu.Unlock()
		return t, true
	}
	t := &pythonTicket{owner: owner, trial: trial, ready: make(chan struct{})}
	if trial {
		q.trialQueue = append(q.trialQueue, t)
	} else {
		q.gradingQueue = append(q.gradingQueue, t)
	}
	q.mu.Unlock()

	select {
	case <-t.ready:
		return t, true
	case <-ctx.Done():
		q.mu.Lock()
		if t.granted {
			// 已获准但调用方同时取消：立即归还名额，避免名额泄漏。
			q.endLocked(t)
			q.dispatchLocked()
		} else if trial {
			q.trialQueue = removeTicket(q.trialQueue, t)
		} else {
			q.gradingQueue = removeTicket(q.gradingQueue, t)
		}
		q.mu.Unlock()
		return nil, false
	}
}

func (q *pythonScheduler) release(t *pythonTicket) {
	if t == nil {
		return
	}
	q.mu.Lock()
	q.endLocked(t)
	q.dispatchLocked()
	q.mu.Unlock()
}

func (q *pythonScheduler) startLocked(t *pythonTicket) {
	t.granted = true
	q.running++
	if t.trial {
		q.trialRunning++
		if t.owner != "" {
			q.trialRunningOwners[t.owner] = true
		}
	} else {
		q.gradingRunning++
	}
	if t.ready != nil {
		close(t.ready)
	}
}

func (q *pythonScheduler) endLocked(t *pythonTicket) {
	q.running--
	if t.trial {
		q.trialRunning--
		if t.owner != "" {
			delete(q.trialRunningOwners, t.owner)
		}
	} else {
		q.gradingRunning--
	}
}

func (q *pythonScheduler) dispatchLocked() {
	for q.running < q.cap {
		var t *pythonTicket
		// 正式判题优先；容量大于 1 且尚无试运行时，至少放行一个试运行请求。
		reserveTrial := q.cap > 1 && q.trialRunning == 0 && len(q.trialQueue) > 0
		if len(q.gradingQueue) > 0 && !reserveTrial {
			t = q.gradingQueue[0]
			q.gradingQueue = q.gradingQueue[1:]
		} else if len(q.trialQueue) > 0 {
			t = q.trialQueue[0]
			q.trialQueue = q.trialQueue[1:]
		} else {
			return
		}
		q.startLocked(t)
	}
}

func (q *pythonScheduler) status() PythonRuntimeStatus {
	q.mu.Lock()
	defer q.mu.Unlock()
	return PythonRuntimeStatus{
		Capacity:       q.cap,
		Running:        q.running,
		TrialRunning:   q.trialRunning,
		GradingRunning: q.gradingRunning,
		Queued:         len(q.trialQueue) + len(q.gradingQueue),
		TrialQueued:    len(q.trialQueue),
		GradingQueued:  len(q.gradingQueue),
	}
}

// trialStatus 查询某个考生的试运行状态：idle / queued / running。
func (q *pythonScheduler) trialStatus(owner string) (state string, position int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.trialRunningOwners[owner] {
		return "running", 0
	}
	for i, t := range q.trialQueue {
		if t.owner == owner {
			return "queued", i + 1
		}
	}
	return "idle", 0
}

func removeTicket(list []*pythonTicket, target *pythonTicket) []*pythonTicket {
	for i, t := range list {
		if t == target {
			copy(list[i:], list[i+1:])
			return list[:len(list)-1]
		}
	}
	return list
}
