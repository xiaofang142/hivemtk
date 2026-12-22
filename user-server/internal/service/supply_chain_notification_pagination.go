package service

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

type supplyChainNotificationMultipartPage struct {
	lines []string
	runes int
	bytes int
}

func supplyChainNotificationMultipartBudget(channel SupplyChainNotificationTemplateChannel) (int, int, bool) {
	switch channel {
	case SupplyChainNotificationChannelInApp:
		return 4000, 0, true
	case SupplyChainNotificationChannelFeishu:
		return 1000, 0, true
	case SupplyChainNotificationChannelWeCom:
		return 900, 1800, true
	case SupplyChainNotificationChannelTelegram:
		return 4096, 0, true
	default:
		return 0, 0, false
	}
}

func supplyChainNotificationMultipartFits(title string, body string, runeLimit int, byteLimit int) bool {
	if runeLimit <= 0 || utf8.RuneCountInString(title)+1+utf8.RuneCountInString(body) > runeLimit {
		return false
	}
	if byteLimit > 0 && len(title)+1+len(body) > byteLimit {
		return false
	}
	return true
}

func supplyChainNotificationPaginateMultipart(channel SupplyChainNotificationTemplateChannel, title string, body string) ([]SupplyChainNotificationRenderedPart, error) {
	runeLimit, byteLimit, valid := supplyChainNotificationMultipartBudget(channel)
	if !valid {
		return nil, ErrSupplyChainNotificationTemplateUnknownChannel
	}
	singlePageRuneLimit, hasSinglePageLimit := supplyChainNotificationChannelLimit(channel)
	if !hasSinglePageLimit || singlePageRuneLimit < runeLimit {
		singlePageRuneLimit = runeLimit
	}
	if supplyChainNotificationMultipartFits(title, body, singlePageRuneLimit, byteLimit) {
		return []SupplyChainNotificationRenderedPart{{
			Index: 1, Total: 1, Title: title, Body: body,
		}}, nil
	}
	worstTitle := fmt.Sprintf("%s（第 %d/%d 页）", title, supplyChainNotificationMultipartMaxPages, supplyChainNotificationMultipartMaxPages)
	if !supplyChainNotificationMultipartFits(worstTitle, "", runeLimit, byteLimit) {
		return nil, errors.New("supply-chain notification multipart title exceeds budget")
	}
	pageRuneLimit := runeLimit - utf8.RuneCountInString(worstTitle) - 1
	pageByteLimit := 0
	if byteLimit > 0 {
		pageByteLimit = byteLimit - len(worstTitle) - 1
	}
	pages := make([]supplyChainNotificationMultipartPage, 0)
	current := supplyChainNotificationMultipartPage{}
	flush := func() {
		pages = append(pages, current)
		current = supplyChainNotificationMultipartPage{}
	}
	appendSegment := func(segment string) bool {
		addedRunes := utf8.RuneCountInString(segment)
		addedBytes := len(segment)
		if len(current.lines) > 0 {
			addedRunes++
			addedBytes++
		}
		if current.runes+addedRunes > pageRuneLimit {
			return false
		}
		if pageByteLimit > 0 && current.bytes+addedBytes > pageByteLimit {
			return false
		}
		current.lines = append(current.lines, segment)
		current.runes += addedRunes
		current.bytes += addedBytes
		return true
	}
	emptyPageFits := func(segment string) bool {
		if utf8.RuneCountInString(segment) > pageRuneLimit {
			return false
		}
		if pageByteLimit > 0 && len(segment) > pageByteLimit {
			return false
		}
		return true
	}
	placeSegment := func(segment string) error {
		if appendSegment(segment) {
			return nil
		}
		if len(current.lines) > 0 {
			flush()
		}
		if appendSegment(segment) {
			return nil
		}
		return errors.New("supply-chain notification multipart segment exceeds budget")
	}
	for _, line := range strings.Split(body, "\n") {
		if emptyPageFits(line) {
			if err := placeSegment(line); err != nil {
				return nil, err
			}
			continue
		}
		if strings.Contains(line, "://") {
			return nil, errors.New("supply-chain notification multipart url exceeds budget")
		}
		chunks, err := supplyChainNotificationSplitLine(line, pageRuneLimit, pageByteLimit)
		if err != nil {
			return nil, err
		}
		for _, chunk := range chunks {
			if err := placeSegment(chunk); err != nil {
				return nil, err
			}
		}
	}
	if len(current.lines) > 0 || len(pages) == 0 {
		flush()
	}
	if len(pages) > supplyChainNotificationMultipartMaxPages {
		return nil, errors.New("supply-chain notification multipart page limit exceeded")
	}
	total := len(pages)
	parts := make([]SupplyChainNotificationRenderedPart, 0, total)
	for index, page := range pages {
		pageTitle := title
		if total > 1 {
			pageTitle = fmt.Sprintf("%s（第 %d/%d 页）", title, index+1, total)
		}
		pageBody := strings.Join(page.lines, "\n")
		if !supplyChainNotificationMultipartFits(pageTitle, pageBody, runeLimit, byteLimit) {
			return nil, errors.New("supply-chain notification multipart page exceeds budget")
		}
		parts = append(parts, SupplyChainNotificationRenderedPart{
			Index: uint(index + 1), Total: uint(total), Title: pageTitle, Body: pageBody,
		})
	}
	return parts, nil
}

func supplyChainNotificationSplitLine(line string, runeLimit int, byteLimit int) ([]string, error) {
	if runeLimit <= 0 || (byteLimit > 0 && byteLimit < utf8.UTFMax) {
		return nil, errors.New("supply-chain notification multipart page budget invalid")
	}
	chunks := make([]string, 0, 1)
	var builder strings.Builder
	currentRunes := 0
	currentBytes := 0
	for _, symbol := range line {
		symbolBytes := utf8.RuneLen(symbol)
		if symbolBytes < 0 {
			return nil, errors.New("supply-chain notification multipart rune invalid")
		}
		if currentRunes > 0 && (currentRunes+1 > runeLimit || byteLimit > 0 && currentBytes+symbolBytes > byteLimit) {
			chunks = append(chunks, builder.String())
			builder.Reset()
			currentRunes = 0
			currentBytes = 0
		}
		if currentRunes+1 > runeLimit || byteLimit > 0 && currentBytes+symbolBytes > byteLimit {
			return nil, errors.New("supply-chain notification multipart rune exceeds budget")
		}
		builder.WriteRune(symbol)
		currentRunes++
		currentBytes += symbolBytes
	}
	if currentRunes > 0 || len(chunks) == 0 {
		chunks = append(chunks, builder.String())
	}
	return chunks, nil
}
