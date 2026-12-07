package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestScoreDocuments_RanksRelevantFirst 重排的核心契约：与 query 词面重合度高的
// 文档必须排在前面。线上 retrieval_rerank 节点长期失败降级，这是补上该服务后
// 必须保证的最低语义。
func TestScoreDocuments_RanksRelevantFirst(t *testing.T) {
	query := "成都哪里有亲子露营，多少钱"
	docs := []string{
		"今天天气不错，群里大家随便聊聊",
		"成都周边亲子露营推荐，报价 300 元一晚，适合带娃",
		"露营装备清单：帐篷、睡袋、气罐",
	}
	got := scoreDocuments(query, docs)
	if len(got) != 3 {
		t.Fatalf("结果数应为 3，实际 %d", len(got))
	}
	byIndex := map[int]float64{}
	for _, r := range got {
		byIndex[r.Index] = r.RelevanceScore
	}
	if byIndex[1] <= byIndex[0] {
		t.Fatalf("成都露营文档分数应高于无关闲聊: %.4f vs %.4f", byIndex[1], byIndex[0])
	}
	if byIndex[1] <= byIndex[2] {
		t.Fatalf("成都露营文档分数应高于纯装备清单: %.4f vs %.4f", byIndex[1], byIndex[2])
	}
	for i, s := range byIndex {
		if s < 0 || s > 1 {
			t.Fatalf("索引 %d 分数 %.4f 越界 [0,1]", i, s)
		}
	}
}

// TestScoreDocuments_EmptyQueryAllZero 空 query 不应 panic，全部 0 分。
func TestScoreDocuments_EmptyQueryAllZero(t *testing.T) {
	got := scoreDocuments("", []string{"任意文档", "another doc"})
	for _, r := range got {
		if r.RelevanceScore != 0 {
			t.Fatalf("空 query 应全 0 分，实际 %v", got)
		}
	}
}

// TestHandleRerank_ResponseShape 响应结构必须与 user-server 的 rerankResponse 契约一致：
// results[].index / results[].relevance_score。
func TestHandleRerank_ResponseShape(t *testing.T) {
	body := `{"model":"local","query":"成都露营","documents":["成都露营基地","无关内容"]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/rerank", strings.NewReader(body))
	w := httptest.NewRecorder()
	handleRerank(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Model   string `json:"model"`
		Results []struct {
			Index          int     `json:"index"`
			RelevanceScore float64 `json:"relevance_score"`
		} `json:"results"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if resp.Model != "local" {
		t.Fatalf("model 应原样回传，实际 %q", resp.Model)
	}
	if len(resp.Results) != 2 {
		t.Fatalf("results 应为 2 条，实际 %d", len(resp.Results))
	}
	if resp.Results[0].Index != 0 {
		t.Fatalf("未指定 top_n 时应保持输入顺序，首条 index 应为 0，实际 %d", resp.Results[0].Index)
	}
}

// TestHandleRerank_RejectsBadInput 缺 query / 空 documents 必须 400，不能静默返回空结果。
func TestHandleRerank_RejectsBadInput(t *testing.T) {
	cases := []string{
		`{"documents":["a"]}`,
		`{"query":"q","documents":[]}`,
		`not-json`,
	}
	for _, body := range cases {
		req := httptest.NewRequest(http.MethodPost, "/v1/rerank", strings.NewReader(body))
		w := httptest.NewRecorder()
		handleRerank(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("输入 %q 应返回 400，实际 %d", body, w.Code)
		}
	}
}

// TestHandleRerank_TopNTruncates top_n 必须按分数降序截断。
func TestHandleRerank_TopNTruncates(t *testing.T) {
	body := `{"query":"成都露营","documents":["无关","成都露营基地","露营"],"top_n":2}`
	req := httptest.NewRequest(http.MethodPost, "/v1/rerank", strings.NewReader(body))
	w := httptest.NewRecorder()
	handleRerank(w, req)
	var resp struct {
		Results []struct {
			Index          int     `json:"index"`
			RelevanceScore float64 `json:"relevance_score"`
		} `json:"results"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if len(resp.Results) != 2 {
		t.Fatalf("top_n=2 应返回 2 条，实际 %d", len(resp.Results))
	}
	if resp.Results[0].Index != 1 {
		t.Fatalf("降序后首条应是索引 1（最相关），实际 %d", resp.Results[0].Index)
	}
}

// TestTokenize_CJKBigram 中文要产出单字与 bigram，否则"成都"这类词匹配不上。
func TestTokenize_CJKBigram(t *testing.T) {
	ts := tokenize("成都露营")
	joined := strings.Join(ts, ",")
	if !strings.Contains(joined, "成都") {
		t.Fatalf("应产出 bigram '成都'，实际 %v", ts)
	}
	if !strings.Contains(joined, "露营") {
		t.Fatalf("应产出 bigram '露营'，实际 %v", ts)
	}
}
