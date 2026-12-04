package service

import "strings"

const (
	degenerateMinRunes         = 400
	degenerateRepeatMinRunes   = 500
	degenerateMaxRunes         = 4000
	degenerateChunkRunes       = 32
	degenerateChunkMinRunes    = 600
	degenerateMaxSentences     = 2000
	degenerateRepeatedRatio    = 0.5
	degenerateSentenceMinRunes = 500
)

func looksDegenerateText(text string) bool {
	trimmed := strings.TrimSpace(text)
	runes := []rune(trimmed)
	if len(runes) < degenerateMinRunes {
		return false
	}
	if len(runes) > degenerateMaxRunes {
		return true
	}
	if len(runes) >= degenerateChunkMinRunes && repeatedRuneChunkRatio(runes) >= degenerateRepeatedRatio {
		return true
	}
	if len(runes) >= degenerateSentenceMinRunes && repeatedSentenceRatio(trimmed) >= degenerateRepeatedRatio {
		return true
	}
	return false
}

func repeatedRuneChunkRatio(runes []rune) float64 {
	if len(runes) < degenerateChunkRunes*2 {
		return 0
	}
	seen := make(map[string]struct{}, len(runes)/degenerateChunkRunes)
	repeated := 0
	total := 0
	for start := 0; start+degenerateChunkRunes <= len(runes); start += degenerateChunkRunes {
		total++
		chunk := string(runes[start : start+degenerateChunkRunes])
		if _, ok := seen[chunk]; ok {
			repeated++
			continue
		}
		seen[chunk] = struct{}{}
	}
	if total == 0 {
		return 0
	}
	return float64(repeated) / float64(total)
}

func repeatedSentenceRatio(text string) float64 {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		switch r {
		case '。', '！', '？', '!', '?', '\n', ';', '；':
			return true
		}
		return false
	})
	if len(fields) < 6 || len(fields) > degenerateMaxSentences {
		return 0
	}
	seen := make(map[string]struct{}, len(fields))
	repeated := 0
	total := 0
	for _, field := range fields {
		sentence := strings.TrimSpace(field)
		if sentence == "" {
			continue
		}
		total++
		if _, ok := seen[sentence]; ok {
			repeated++
			continue
		}
		seen[sentence] = struct{}{}
	}
	if total == 0 {
		return 0
	}
	return float64(repeated) / float64(total)
}
