package grader

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	DefaultBaseURL = "https://api.deepseek.com"
	DefaultModel   = "deepseek-flash"
	DefaultTimeout = 30 * time.Second
)

type Config struct {
	Enabled        bool   `json:"enabled"`
	APIKey         string `json:"api_key"`
	BaseURL        string `json:"base_url"`
	Model          string `json:"model"`
	TimeoutMS      int    `json:"timeout_ms"`
	MaxConcurrency int    `json:"max_concurrency"`
	AutoApply      bool   `json:"auto_apply"`
}

func (c Config) Normalized() Config {
	if c.BaseURL == "" {
		c.BaseURL = DefaultBaseURL
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	if c.Model == "" {
		c.Model = DefaultModel
	}
	if c.TimeoutMS <= 0 {
		c.TimeoutMS = int(DefaultTimeout / time.Millisecond)
	}
	if c.MaxConcurrency <= 0 {
		c.MaxConcurrency = 2
	}
	return c
}

type Request struct {
	Stem      string
	Reference string
	RunInput  string
	Code      string
	Stdout    string
	Stderr    string
	MaxScore  float64
	HasImage  bool
}

type Result struct {
	Score   float64
	Comment string
	Model   string
}

func httpClient(timeoutMS int) *http.Client {
	return &http.Client{Timeout: time.Duration(timeoutMS) * time.Millisecond}
}

// Test 调用 GET /models 验证 Key 与连通性。
func Test(ctx context.Context, cfg Config) error {
	cfg = cfg.Normalized()
	if strings.TrimSpace(cfg.APIKey) == "" {
		return errors.New("未填写 DeepSeek API Key")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.BaseURL+"/models", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	resp, err := httpClient(cfg.TimeoutMS).Do(req)
	if err != nil {
		return fmt.Errorf("连接 DeepSeek 失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("DeepSeek 返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

const systemPrompt = `你是严谨的编程题阅卷老师。根据题目要求、评分要点和学生代码的运行结果打分。
只输出一个 JSON 对象，格式为 {"score": 数字, "comment": "简短中文评语"}。
score 必须在 0 到题目满分之间，可以给小数。不要输出 JSON 以外的任何内容。`

// Grade 调用 DeepSeek Chat Completions 接口（OpenAI 兼容）完成一道程序题评分。
func Grade(ctx context.Context, cfg Config, req Request) (Result, error) {
	cfg = cfg.Normalized()
	if strings.TrimSpace(cfg.APIKey) == "" {
		return Result{}, errors.New("未配置 DeepSeek API Key")
	}
	var ub strings.Builder
	fmt.Fprintf(&ub, "【题目】\n%s\n\n", req.Stem)
	if req.HasImage {
		ub.WriteString("（题干含图片，文本中未包含图片内容，请根据文字部分评分）\n\n")
	}
	fmt.Fprintf(&ub, "【满分】%g\n\n", req.MaxScore)
	if strings.TrimSpace(req.Reference) != "" {
		fmt.Fprintf(&ub, "【评分要点/参考答案】\n%s\n\n", req.Reference)
	}
	if req.RunInput != "" {
		fmt.Fprintf(&ub, "【程序输入 stdin】\n%s\n\n", req.RunInput)
	}
	fmt.Fprintf(&ub, "【学生代码】\n```python\n%s\n```\n\n", req.Code)
	fmt.Fprintf(&ub, "【运行输出 stdout】\n%s\n\n", req.Stdout)
	if strings.TrimSpace(req.Stderr) != "" {
		fmt.Fprintf(&ub, "【标准错误 stderr】\n%s\n", req.Stderr)
	}

	payload := map[string]any{
		"model": cfg.Model,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": ub.String()},
		},
		"response_format": map[string]string{"type": "json_object"},
		"temperature":     0.2,
		"stream":          false,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Result{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := httpClient(cfg.TimeoutMS).Do(httpReq)
	if err != nil {
		return Result{}, fmt.Errorf("请求 DeepSeek 失败: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		var eb struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		msg := strings.TrimSpace(string(respBody))
		if json.Unmarshal(respBody, &eb) == nil && eb.Error.Message != "" {
			msg = eb.Error.Message
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return Result{}, fmt.Errorf("DeepSeek 返回 %d: %s", resp.StatusCode, msg)
	}
	var parsed struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return Result{}, fmt.Errorf("解析 DeepSeek 响应失败: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return Result{}, errors.New("DeepSeek 未返回结果")
	}
	content := strings.TrimSpace(parsed.Choices[0].Message.Content)
	content = stripCodeFence(content)
	if i, j := strings.Index(content, "{"), strings.LastIndex(content, "}"); i >= 0 && j > i {
		content = content[i : j+1]
	}
	var out struct {
		Score   *float64 `json:"score"`
		Comment string   `json:"comment"`
	}
	if err := json.Unmarshal([]byte(content), &out); err != nil || out.Score == nil {
		return Result{}, fmt.Errorf("AI 返回内容不是合法评分 JSON: %s", truncate(content, 120))
	}
	score := *out.Score
	if score < 0 {
		score = 0
	}
	if score > req.MaxScore {
		score = req.MaxScore
	}
	model := parsed.Model
	if model == "" {
		model = cfg.Model
	}
	return Result{Score: round2(score), Comment: out.Comment, Model: model}, nil
}

func stripCodeFence(s string) string {
	if !strings.HasPrefix(s, "```") {
		return s
	}
	if i := strings.Index(s, "\n"); i >= 0 {
		s = s[i+1:]
	}
	if j := strings.LastIndex(s, "```"); j >= 0 {
		s = s[:j]
	}
	return strings.TrimSpace(s)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}

func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}
