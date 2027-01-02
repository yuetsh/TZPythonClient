package judge

import (
	"context"
	"encoding/binary"
	"time"

	"github.com/tetratelabs/wazero/api"
)

var epoch = time.Now()

func monotonicNS() int64 { return time.Since(epoch).Nanoseconds() }

// CPython 3.12 的 sleep 使用绝对单调时钟。wazero 1.7 默认只处理相对超时。
// 沙箱只允许等待单个时钟事件，退出时必须同时打断宿主侧的等待。
func pollClock(ctx context.Context, m api.Module, in, out, n, result uint32) uint32 {
	const (
		fault       = 21
		unsupported = 58
	)
	if n != 1 {
		return unsupported
	}
	mem := m.Memory()
	sub, ok := mem.Read(in, 48)
	if !ok {
		return fault
	}
	if sub[8] != 0 {
		return unsupported
	}
	le := binary.LittleEndian
	delay := int64(le.Uint64(sub[24:]))
	if delay < 0 {
		return unsupported
	}
	switch le.Uint16(sub[40:]) {
	case 0:
	case 1:
		switch le.Uint32(sub[16:]) {
		case 0:
			delay -= time.Now().UnixNano()
		case 1:
			delay -= monotonicNS()
		default:
			return unsupported
		}
	default:
		return unsupported
	}
	var event [32]byte
	copy(event[:8], sub[:8])
	if !mem.Write(out, event[:]) || !mem.WriteUint32Le(result, 1) {
		return fault
	}
	if delay > 0 {
		timer := time.NewTimer(time.Duration(delay))
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
		}
	}
	return 0
}
