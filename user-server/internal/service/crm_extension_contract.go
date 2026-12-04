package service

import "strings"

type CRMBusinessDictionary []CRMDictionaryItem

type CRMDictionaryItem struct {
	Code    string `json:"code"`
	Enabled bool   `json:"enabled"`
}

func (d CRMBusinessDictionary) AllowsNew(code string) bool {
	for _, it := range d {
		if it.Code == code {
			return it.Enabled
		}
	}
	return false
}

func (d CRMBusinessDictionary) HasHistorical(code string) bool {
	for _, it := range d {
		if it.Code == code {
			return true
		}
	}
	return false
}

type CRMSearchPage struct {
	Page     int
	PageSize int
	Total    int64
	Items    int
}

func (p CRMSearchPage) TotalAll() int64  { return p.Total }
func (p CRMSearchPage) TotalOnPage() int { return p.Items }

type CRMSourceRef struct {
	AccountID string
	MessageID string
}

func (r CRMSourceRef) Valid() bool { return r.AccountID != "" && r.MessageID != "" }
func (r CRMSourceRef) ScopeKey() string {
	return strings.TrimSpace(r.AccountID) + ":" + strings.TrimSpace(r.MessageID)
}

type CRMAssistantToolGuard struct {
	Name     string
	ReadOnly bool
}

func (g CRMAssistantToolGuard) Allowed() bool { return g.ReadOnly }

type CRMActionDraft struct {
	Approved bool
}

func (d CRMActionDraft) Executable() bool { return d.Approved }
