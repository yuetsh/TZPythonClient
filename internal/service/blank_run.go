package service

import (
	"strings"

	"tzpython/internal/model"
)

// blankReferenceCode 用每空第一个非空可接受答案填充代码模板，得到参考程序。
// 用于代码填空题按运行结果判分：学生填写内容与标准答案文本不一致但运行输出一致时也算对。
func blankReferenceCode(q model.Question) (string, bool) {
	if strings.TrimSpace(q.CodeTemplate) == "" || len(q.Blanks) == 0 {
		return "", false
	}
	blanks := make([]string, len(q.Blanks))
	for i, b := range q.Blanks {
		picked := ""
		for _, a := range b.Accept {
			if strings.TrimSpace(a) != "" {
				picked = a
				break
			}
		}
		if picked == "" {
			return "", false
		}
		blanks[i] = picked
	}
	return fillBlankTemplate(q.CodeTemplate, blanks), true
}

// blankCanRunGrade 判断该填空题是否具备运行判分条件（有代码模板且每空都有参考答案）。
func blankCanRunGrade(q model.Question) bool {
	if q.Type != "blank" {
		return false
	}
	_, ok := blankReferenceCode(q)
	return ok
}

// blankAllFilled 检查学生是否填写了全部空格。
func blankAllFilled(q model.Question, blanks []string) bool {
	if len(q.Blanks) == 0 || len(blanks) < len(q.Blanks) {
		return false
	}
	for i := range q.Blanks {
		if strings.TrimSpace(blanks[i]) == "" {
			return false
		}
	}
	return true
}

// normalizeRunOutput 归一化程序输出用于比较：统一换行、去掉行尾空白和末尾空行。
func normalizeRunOutput(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}
