// Command rerank-server 是本地重排 HTTP 服务（私域基线，零外部依赖）。
//
// 用途：user-server 的混合检索在 retrieval_rerank 节点调用 `{base}/v1/rerank`。
// 线上此前没有任何 rerank 实现（compose 无 mtk-rerank、无独立二进制），每次检索
// 都在 dial 127.0.0.1:8209 失败后降级用原始融合结果，节点长期报
// `retrieval_rerank_failed`。本服务补上这一段，协议与既有客户端契约一致：
//
//	POST /v1/rerank
//	{"model":"local","query":"...","documents":["...","..."]}
//	→
//	{"model":"local","results":[{"index":0,"relevance_score":0.83}, ...]}
//
// 算法：中文按字 bigram、英文按词切分做 TF 加权余弦相似度，纯内存、无模型下载。
// 这不是 cross-encoder 精排，但足以把与 query 词面重合度高的文档排到前面，
// 比「降级用原始融合结果」严格更好；未命中任何词元的文档得 0 分自然沉底。
package main

import (
	"encoding/json"
	"flag"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"unicode"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/pkg/utils/logger"
)

type rerankRequest struct {
	Model     string   `json:"model"`
	Query     string   `json:"query"`
	Documents []string `json:"documents"`
	TopN      int      `json:"top_n,omitempty"`
}

type rerankResult struct {
	Index          int     `json:"index"`
	RelevanceScore float64 `json:"relevance_score"`
}

type rerankResponse struct {
	Model   string         `json:"model"`
	Results []rerankResult `json:"results"`
}

type errorResponse struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

// tokenize 把文本切成用于相关性打分的词元。
// 中日韩字符取单字 + 相邻 bigram（中文无空白分词，bigram 已经能捕获"成都""露营"这类词）；
// 拉丁字母/数字按连续段取小写词。其余标点空白直接丢弃。
func tokenize(s string) []string {
	runes := []rune(strings.ToLower(s))
	out := make([]string, 0, len(runes))
	var word []rune
	flush := func() {
		if len(word) > 0 {
			out = append(out, string(word))
			word = word[:0]
		}
	}
	var prevCJK rune
	for _, r := range runes {
		switch {
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r):
			flush()
			out = append(out, string(r))
			if prevCJK != 0 {
				out = append(out, string(prevCJK)+string(r))
			}
			prevCJK = r
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			prevCJK = 0
			word = append(word, r)
		default:
			prevCJK = 0
			flush()
		}
	}
	flush()
	return out
}

// termFreq 统计词元频次。
func termFreq(tokens []string) map[string]float64 {
	tf := make(map[string]float64, len(tokens))
	for _, t := range tokens {
		tf[t]++
	}
	return tf
}

// scoreDocuments 对每个文档算与 query 的余弦相似度（TF 加权）。
// 用 `1+log(tf)` 抑制长文档里高频词的支配，再按向量长度归一化，
// 这样"长文档因为长而处处命中"不会压过真正主题相关的短文档。
func scoreDocuments(query string, docs []string) []rerankResult {
	qTF := termFreq(tokenize(query))
	qWeight := make(map[string]float64, len(qTF))
	var qNorm float64
	for t, c := range qTF {
		w := 1 + math.Log(c)
		qWeight[t] = w
		qNorm += w * w
	}
	qNorm = math.Sqrt(qNorm)

	results := make([]rerankResult, 0, len(docs))
	for i, d := range docs {
		score := 0.0
		if qNorm > 0 {
			dTF := termFreq(tokenize(d))
			var dot, dNorm float64
			for t, c := range dTF {
				w := 1 + math.Log(c)
				dNorm += w * w
				if qw, ok := qWeight[t]; ok {
					dot += qw * w
				}
			}
			if dNorm > 0 {
				score = dot / (qNorm * math.Sqrt(dNorm))
			}
		}
		// 截断到 [0,1] 并保留 6 位，避免浮点尾数进日志
		if score < 0 {
			score = 0
		}
		if score > 1 {
			score = 1
		}
		results = append(results, rerankResult{Index: i, RelevanceScore: math.Round(score*1e6) / 1e6})
	}
	return results
}

// sortByScore 按相关性降序（同分保持原索引序，稳定），供 top_n 截断。
func sortByScore(results []rerankResult) {
	for i := 1; i < len(results); i++ {
		for j := i; j > 0; j-- {
			if results[j].RelevanceScore > results[j-1].RelevanceScore {
				results[j], results[j-1] = results[j-1], results[j]
				break
			}
		}
	}
}

func handleRerank(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		writeError(w, "method not allowed, use POST", "invalid_request_error")
		return
	}
	var req rerankRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
	if err := dec.Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		writeError(w, "invalid JSON: "+err.Error(), "invalid_request_error")
		return
	}
	if strings.TrimSpace(req.Query) == "" {
		w.WriteHeader(http.StatusBadRequest)
		writeError(w, "query is required", "invalid_request_error")
		return
	}
	if len(req.Documents) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		writeError(w, "documents must not be empty", "invalid_request_error")
		return
	}
	results := scoreDocuments(req.Query, req.Documents)
	if req.TopN > 0 && req.TopN < len(results) {
		sortByScore(results)
		results = results[:req.TopN]
	}
	model := req.Model
	if model == "" {
		model = "local-rerank"
	}
	writeJSON(w, rerankResponse{Model: model, Results: results})
}

func writeJSON(w http.ResponseWriter, v any) {
	if err := json.NewEncoder(w).Encode(v); err != nil {
		logger.Warnf("[rerank-server] 写响应失败: %v", err)
	}
}

func writeError(w http.ResponseWriter, msg, typ string) {
	var e errorResponse
	e.Error.Message = msg
	e.Error.Type = typ
	_ = json.NewEncoder(w).Encode(e)
}

func main() {
	port := flag.Int("port", envInt("RERANK_PORT", config.DefaultRerankPort), "HTTP 监听端口")
	flag.Parse()

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/rerank", handleRerank)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","service":"rerank-server"}`))
	})

	logger.Infof("[rerank-server] 启动 port=%d（本地 TF 加权余弦重排，无外部模型）", *port)
	srv := &http.Server{Addr: ":" + strconv.Itoa(*port), Handler: mux}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Errorf("[rerank-server] 监听失败: %v", err)
		os.Exit(1)
	}
}

func envInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}
