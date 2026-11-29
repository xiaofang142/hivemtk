package mail

import (
	"errors"
	"strings"
)

// sanitizeHeaderValue 头值只允许单行：CR/LF 是 SMTP 头注入的载体（追加
// Bcc/Reply-To 等任意头）。net/smtp 只校验信封地址（MAIL FROM/RCPT TO），
// 不校验 DATA 段里我们自己拼的头。
//
// 与单封侧 internal/email/service/sanitizeEmailHeader 同一判据（拒绝而非
// 折叠）：群发主题来自线索导入字段的模板替换，静默折叠会把"可疑输入"变成
// "看起来正常的标题"，让注入尝试在日志和结果里都不留痕（FX-16 / F-S053-07）。
func sanitizeHeaderValue(v string) (string, error) {
	if strings.ContainsAny(v, "\r\n") {
		return "", errors.New("邮件头部字段不允许包含换行符")
	}
	return strings.TrimSpace(v), nil
}
