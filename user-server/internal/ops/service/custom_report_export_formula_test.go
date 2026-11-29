// custom_report_export_formula_test.go —— F-S052-04 回归：CSV 公式注入中和。
package service

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"

	"hivemtk-user/internal/ops/model"
)

func TestExportReportDataCSV_FormulaNeutralised(t *testing.T) {
	values := []any{
		"=1+1",
		"+SUM(A1)",
		"-2+3",
		"@SUM(A1)",
		"\t=1+1",
		"\r=1+1",
		"＝1+1",
		"hello",
		123,
	}
	data := &model.ReportData{
		Dimensions: []string{"cell"},
		Data:       make([]map[string]any, 0, len(values)),
	}
	for _, v := range values {
		data.Data = append(data.Data, map[string]any{"cell": v})
	}

	var buf bytes.Buffer
	if err := ExportReportDataCSV(&buf, data); err != nil {
		t.Fatalf("ExportReportDataCSV: %v", err)
	}

	records, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatalf("parse exported CSV: %v", err)
	}
	if len(records) != len(values)+1 {
		t.Fatalf("期望 %d 行（含表头），got %d: %q", len(values)+1, len(records), records)
	}

	dangerous := []string{"=1+1", "+SUM(A1)", "-2+3", "@SUM(A1)", "\t=1+1", "\r=1+1", "＝1+1"}
	for i, raw := range dangerous {
		got := records[i+1][0]
		if !strings.HasPrefix(got, "'") {
			t.Fatalf("第 %d 个危险单元格未中和：input=%q output=%q", i, raw, got)
		}
	}
	if got := records[len(dangerous)+1][0]; got != "hello" {
		t.Fatalf("普通字符串不应被改写，got %q", got)
	}
	if got := records[len(dangerous)+2][0]; got != "123" {
		t.Fatalf("数值单元格不应被加引号（否则变成文本），got %q", got)
	}
}
