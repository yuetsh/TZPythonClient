package service

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// NetworkTarget 是一项外网可达性检测结果。
type NetworkTarget struct {
	Name      string `json:"name"`
	URL       string `json:"url"`
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// NetworkStatus 是教师机外网连接检测结果。
type NetworkStatus struct {
	Online    bool            `json:"online"`
	CheckedAt string          `json:"checked_at"`
	Targets   []NetworkTarget `json:"targets"`
}

func probeURL(client *http.Client, t NetworkTarget) NetworkTarget {
	start := time.Now()
	resp, err := client.Get(t.URL)
	t.LatencyMS = time.Since(start).Milliseconds()
	if err != nil {
		t.OK = false
		t.Error = err.Error()
		if len(t.Error) > 200 {
			t.Error = t.Error[:200]
		}
		return t
	}
	resp.Body.Close()
	t.OK = true
	return t
}

// CheckNetwork 检测能否访问外网：探测数据中心健康接口与 AI 服务地址。
// 任一目标返回 HTTP 响应即视为外网连通。
func (s *Service) CheckNetwork() NetworkStatus {
	centerBase := ""
	if cfg := s.GetReportConfig(); strings.TrimSpace(cfg.URL) != "" {
		if base, err := centerBaseURL(cfg.URL); err == nil {
			centerBase = base
		}
	}
	if centerBase == "" {
		if base, err := centerBaseURL(DefaultReportURL); err == nil {
			centerBase = base
		}
	}
	aiBase := strings.TrimRight(strings.TrimSpace(s.getAIConfig().BaseURL), "/")
	if _, err := url.ParseRequestURI(aiBase); err != nil || aiBase == "" {
		aiBase = "https://api.deepseek.com"
	}
	targets := []NetworkTarget{
		{Name: "数据中心", URL: centerBase + "/api/health"},
		{Name: "DeepSeek", URL: aiBase + "/models"},
	}
	client := &http.Client{Timeout: 5 * time.Second}
	var wg sync.WaitGroup
	for i := range targets {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			targets[i] = probeURL(client, targets[i])
		}(i)
	}
	wg.Wait()
	status := NetworkStatus{CheckedAt: nowStr(), Targets: targets}
	for _, t := range targets {
		if t.OK {
			status.Online = true
			break
		}
	}
	return status
}
