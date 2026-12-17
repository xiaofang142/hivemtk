package dto

type WorkflowVersionCreateRequest struct {
	WorkflowID  string         `json:"workflow_id" binding:"required"`
	Name        string         `json:"name" binding:"required"`
	Description string         `json:"description"`
	Definition  map[string]any `json:"definition" binding:"required"`
	Changelog   string         `json:"changelog"`
	CreatedBy   string         `json:"created_by"`
}

type WorkflowVersionUpdateRequest struct {
	Name             string         `json:"name" binding:"required"`
	Description      string         `json:"description"`
	Definition       map[string]any `json:"definition" binding:"required"`
	Changelog        string         `json:"changelog"`
	ExpectedRevision *int           `json:"expected_revision" binding:"required,gte=0"`
}

type WorkflowVersionPublishRequest struct {
	ExpectedRevision *int `json:"expected_revision" binding:"required,gte=0"`
}

type WorkflowExecuteRequest struct {
	WorkflowID     string         `json:"workflow_id" binding:"required"`
	TriggerPayload map[string]any `json:"trigger_payload"`
}
