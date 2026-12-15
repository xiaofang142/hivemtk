package dto

import "encoding/json"

type CRMCustomerSaveRequest struct {
	Name                string  `json:"name" binding:"required"`
	Phone               *string `json:"phone"`
	Email               *string `json:"email"`
	Industry            *string `json:"industry"`
	BusinessType        *string `json:"business_type"`
	RequirementCategory *string `json:"requirement_category"`
	SourceAccountID     *string `json:"source_account_id"`
	SourceChannel       *string `json:"source_channel"`
	OwnerUserID         *uint   `json:"owner_user_id"`
	Tags                string  `json:"tags"`
}

type CRMEntitySaveRequest struct {
	Name             string `json:"name" binding:"required"`
	CustomerID       string `json:"customer_id" binding:"required"`
	ChannelAccountID *uint  `json:"channel_account_id,omitempty"`
	ContactInfo      string `json:"contact_info"`
	Role             string `json:"role"`
	Remark           string `json:"remark"`
	Tags             string `json:"tags"`
	Source           string `json:"source"`
	SourceRef        string `json:"source_ref"`
}

type CRMDedupeScanRequest struct {
	MaxCustomers    int      `json:"max_customers"`
	NameThreshold   int      `json:"name_threshold"`
	SameAccountOnly bool     `json:"same_account_only"`
	EntityTypes     []string `json:"entity_types" binding:"max=3"`
	EntityType      string   `json:"entity_type"`
	Cursor          string   `json:"cursor" binding:"max=512"`
}

type CRMMergeRequest struct {
	PrimaryID       string   `json:"primary_id" binding:"required,max=36"`
	SecondaryID     string   `json:"secondary_id" binding:"required,max=36"`
	Reason          string   `json:"reason" binding:"max=1000"`
	EntityType      string   `json:"entity_type"`
	RightEntityType string   `json:"right_entity_type"`
	EntityTypes     []string `json:"entity_types"`
}

type CRMImportRowDTO struct {
	CompanyID           json.Number `json:"company_id"`
	BusinessType        string      `json:"business_type"`
	RequirementCategory string      `json:"requirement_category"`
	Name                string      `json:"name"`
	Phone               string      `json:"phone"`
	Email               string      `json:"email"`
	Industry            string      `json:"industry"`
	SourceAccountID     string      `json:"source_account_id"`
	SourceChannel       string      `json:"source_channel"`
	OwnerUserID         uint        `json:"owner_user_id"`
	Tags                string      `json:"tags"`
}

type CRMImportRequest struct {
	EntityType    string            `json:"entity_type"`
	EntityTypes   []string          `json:"entity_types"`
	Entity        string            `json:"entity"`
	Type          string            `json:"type"`
	Format        string            `json:"format"`
	DedupStrategy string            `json:"dedup_strategy"`
	Rows          []CRMImportRowDTO `json:"rows" binding:"required"`
	FileName      string            `json:"file_name"`
}

// CRMArchiveClueRequest US2 归档对接入参（T031）。
type CRMArchiveClueRequest struct {
	ClueID          string `json:"clue_id" binding:"required"`
	CustomerID      string `json:"customer_id"`
	Phone           string `json:"phone"`
	Email           string `json:"email"`
	WechatOpenID    string `json:"wechat_open_id"`
	DouyinOpenID    string `json:"douyin_open_id"`
	XiaohongshuID   string `json:"xiaohongshu_id"`
	Name            string `json:"name"`
	Industry        string `json:"industry"`
	SourceAccountID string `json:"source_account_id"`
	SourceChannel   string `json:"source_channel"`
	OwnerUserID     uint   `json:"owner_user_id"`
	Summary         string `json:"summary"`
	EvidenceJSON    string `json:"evidence_json"`
}
