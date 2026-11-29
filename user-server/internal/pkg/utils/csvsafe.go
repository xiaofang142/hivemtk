package utils

import "strings"

// csvFormulaPrefixes CSV 公式起始字符。
//
// Excel/LibreOffice 会把以 = + - @（以及 TAB/CR/LF）开头的单元格当公式执行，
// 引号加倍并不能阻止；全角 ＝＋－＠ 一并覆盖（部分中文输入法/旧版 Excel 同样识别）。
var csvFormulaPrefixes = []string{"=", "+", "-", "@", "＝", "＋", "－", "＠", "\t", "\r", "\n"}

// CSVSafeCell 中和 CSV 公式注入（OWASP 显示层中和：前置单引号按文本渲染）。
//
// 只用于字符串单元格；数值单元格不要走这里——负数（如 -5）是值不是公式，
// 加前置单引号会把它变成文本，破坏下游求和/排序。
func CSVSafeCell(v string) string {
	trimmed := strings.TrimLeft(v, " \t\r\n")
	for _, p := range csvFormulaPrefixes {
		if strings.HasPrefix(trimmed, p) {
			return "'" + v
		}
	}
	if strings.ContainsAny(v, "\r\n") {
		return "'" + v
	}
	return v
}
