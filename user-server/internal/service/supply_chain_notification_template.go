package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

type SupplyChainNotificationTemplateChannel string

const (
	SupplyChainNotificationChannelInApp    SupplyChainNotificationTemplateChannel = "in_app"
	SupplyChainNotificationChannelFeishu   SupplyChainNotificationTemplateChannel = "feishu"
	SupplyChainNotificationChannelWeCom    SupplyChainNotificationTemplateChannel = "wecom"
	SupplyChainNotificationChannelTelegram SupplyChainNotificationTemplateChannel = "telegram"
)

const (
	SupplyChainNotificationRenderModeSingle    = "single"
	SupplyChainNotificationRenderModeMultipart = "multipart"
)

const (
	SupplyChainNotificationSensitivityPolicySafeTask = "safe_task"
	SupplyChainNotificationSensitivityPolicyFullLead = "full_lead"
)

const (
	SupplyChainNotificationVariableBuyerSummary  = "buyer_summary"
	SupplyChainNotificationVariableSellerSummary = "seller_summary"
	SupplyChainNotificationVariableBuyerProfile  = "buyer_profile"
	SupplyChainNotificationVariableBuyerItems    = "buyer_items"
	SupplyChainNotificationVariableSellerProfile = "seller_profile"
	SupplyChainNotificationVariableSellerItems   = "seller_items"
	SupplyChainNotificationVariableMatchSummary  = "match_summary"
)

const (
	SupplyChainNotificationVariableBuyerLead             = "buyer_lead"
	SupplyChainNotificationVariableSellerLead            = "seller_lead"
	SupplyChainNotificationVariableBuyerEvidenceURL      = "buyer_evidence_url"
	SupplyChainNotificationVariableSellerEvidenceURL     = "seller_evidence_url"
	SupplyChainNotificationVariableBuyerConversationURL  = "buyer_conversation_url"
	SupplyChainNotificationVariableSellerConversationURL = "seller_conversation_url"
)

const (
	supplyChainNotificationFullContentVariableMaxLength = 200000
	supplyChainNotificationMultipartMaxPages            = 20
)

type SupplyChainNotificationVariableType string

const (
	SupplyChainNotificationVariableTypeString  SupplyChainNotificationVariableType = "string"
	SupplyChainNotificationVariableTypeText    SupplyChainNotificationVariableType = "text"
	SupplyChainNotificationVariableTypeInteger SupplyChainNotificationVariableType = "integer"
	SupplyChainNotificationVariableTypeLink    SupplyChainNotificationVariableType = "link"
)

type SupplyChainNotificationSensitivity string

const (
	SupplyChainNotificationSensitivityPublic    SupplyChainNotificationSensitivity = "public"
	SupplyChainNotificationSensitivityInternal  SupplyChainNotificationSensitivity = "internal"
	SupplyChainNotificationSensitivitySensitive SupplyChainNotificationSensitivity = "sensitive"
)

type SupplyChainNotificationTemplateReleaseAction string

const (
	SupplyChainNotificationTemplateReleaseCreate   SupplyChainNotificationTemplateReleaseAction = "create"
	SupplyChainNotificationTemplateReleasePublish  SupplyChainNotificationTemplateReleaseAction = "publish"
	SupplyChainNotificationTemplateReleaseRollback SupplyChainNotificationTemplateReleaseAction = "rollback"
)

var (
	ErrSupplyChainNotificationTemplateUnknownChannel             = errors.New("supply-chain notification template unknown channel")
	ErrSupplyChainNotificationTemplateInvalidVersion             = errors.New("supply-chain notification template invalid version")
	ErrSupplyChainNotificationTemplateDuplicateVersion           = errors.New("supply-chain notification template duplicate version")
	ErrSupplyChainNotificationTemplateUnknownVersion             = errors.New("supply-chain notification template unknown version")
	ErrSupplyChainNotificationTemplateInvalidSchema              = errors.New("supply-chain notification template invalid schema")
	ErrSupplyChainNotificationTemplateInvalidSnapshot            = errors.New("supply-chain notification template invalid snapshot")
	ErrSupplyChainNotificationTemplateSensitiveVariableForbidden = errors.New("supply-chain notification template sensitive variable forbidden")
	ErrSupplyChainNotificationTemplateNotPublished               = errors.New("supply-chain notification template not published")
	ErrSupplyChainNotificationTemplateDisabled                   = errors.New("supply-chain notification template disabled")
	ErrSupplyChainNotificationVariableMissing                    = errors.New("supply-chain notification template variable missing")
	ErrSupplyChainNotificationVariableUnauthorized               = errors.New("supply-chain notification template variable unauthorized")
	ErrSupplyChainNotificationVariableTypeMismatch               = errors.New("supply-chain notification template variable type mismatch")
	ErrSupplyChainNotificationVariableTooLong                    = errors.New("supply-chain notification template variable too long")
	ErrSupplyChainNotificationLinkInvalid                        = errors.New("supply-chain notification template link invalid")
	ErrSupplyChainNotificationBodyTooLong                        = errors.New("supply-chain notification template body too long")
	ErrSupplyChainNotificationTokenForbidden                     = errors.New("supply-chain notification template token forbidden")
	ErrSupplyChainNotificationViewModelInvalid                   = errors.New("supply-chain notification template view model invalid")
)

var (
	supplyChainNotificationPlaceholderPattern = regexp.MustCompile(`\{\{\s*([a-z][a-z0-9_]*)\s*\}\}`)
	supplyChainNotificationVariablePattern    = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	supplyChainNotificationBearerPattern      = regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]+`)
	supplyChainNotificationTokenQueryPattern  = regexp.MustCompile(`(?i)(?:^|[?&;\s])(?:access_token|id_token|auth_token|refresh_token|token|auth|authorization|bearer|secret)\s*=`)
)

type SupplyChainNotificationVariableSchema struct {
	Name        string                              `json:"name"`
	Type        SupplyChainNotificationVariableType `json:"type"`
	Required    bool                                `json:"required"`
	Sensitivity SupplyChainNotificationSensitivity  `json:"sensitivity"`
	MinLength   int                                 `json:"min_length"`
	MaxLength   int                                 `json:"max_length"`
}

func (schema *SupplyChainNotificationVariableSchema) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	var decoded SupplyChainNotificationVariableSchema
	for _, field := range []struct {
		snakeCase  string
		pascalCase string
		target     any
	}{
		{"name", "Name", &decoded.Name},
		{"type", "Type", &decoded.Type},
		{"required", "Required", &decoded.Required},
		{"sensitivity", "Sensitivity", &decoded.Sensitivity},
		{"min_length", "MinLength", &decoded.MinLength},
		{"max_length", "MaxLength", &decoded.MaxLength},
	} {
		raw, exists := fields[field.snakeCase]
		if !exists {
			raw, exists = fields[field.pascalCase]
		}
		if !exists {
			continue
		}
		if err := json.Unmarshal(raw, field.target); err != nil {
			return err
		}
	}
	*schema = decoded
	return nil
}

type SupplyChainNotificationTemplate struct {
	TenantID          uint
	Channel           SupplyChainNotificationTemplateChannel
	Version           uint32
	Title             string
	Body              string
	Variables         []SupplyChainNotificationVariableSchema
	SensitivityPolicy string
	RenderMode        string
}

type SupplyChainNotificationTemplateSnapshot struct {
	TenantID          uint
	Channel           SupplyChainNotificationTemplateChannel
	Version           uint32
	Title             string
	Body              string
	Variables         []SupplyChainNotificationVariableSchema
	SensitivityPolicy string
	RenderMode        string
}

type SupplyChainNotificationFieldValue struct {
	Name        string                             `json:"name"`
	Value       string                             `json:"value"`
	Sensitivity SupplyChainNotificationSensitivity `json:"sensitivity"`
	Authorized  bool                               `json:"authorized"`
}

type SupplyChainNotificationSafeViewModel struct {
	TenantID       uint                                `json:"tenant_id"`
	NotificationID string                              `json:"notification_id"`
	EventID        string                              `json:"event_id"`
	Fields         []SupplyChainNotificationFieldValue `json:"fields"`
}

type SupplyChainNotificationRenderedPart struct {
	Index uint   `json:"index"`
	Total uint   `json:"total"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

type SupplyChainNotificationRenderedNotification struct {
	TenantID        uint                                   `json:"tenant_id"`
	Channel         SupplyChainNotificationTemplateChannel `json:"channel"`
	TemplateVersion uint32                                 `json:"template_version"`
	NotificationID  string                                 `json:"notification_id"`
	EventID         string                                 `json:"event_id"`
	Title           string                                 `json:"title"`
	Body            string                                 `json:"body"`
	RenderMode      string                                 `json:"render_mode,omitempty"`
	Parts           []SupplyChainNotificationRenderedPart  `json:"parts,omitempty"`
}

type SupplyChainNotificationTemplateReleaseRecord struct {
	TenantID    uint
	Channel     SupplyChainNotificationTemplateChannel
	Action      SupplyChainNotificationTemplateReleaseAction
	FromVersion uint32
	ToVersion   uint32
}

type supplyChainNotificationTemplateVersionKey struct {
	tenantID uint
	channel  SupplyChainNotificationTemplateChannel
	version  uint32
}

type supplyChainNotificationTemplateChannelKey struct {
	tenantID uint
	channel  SupplyChainNotificationTemplateChannel
}

type SupplyChainNotificationTemplateRegistry struct {
	versions  map[supplyChainNotificationTemplateVersionKey]SupplyChainNotificationTemplate
	published map[supplyChainNotificationTemplateVersionKey]bool
	active    map[supplyChainNotificationTemplateChannelKey]uint32
	disabled  map[supplyChainNotificationTemplateChannelKey]bool
	records   []SupplyChainNotificationTemplateReleaseRecord
}

func NewSupplyChainNotificationTemplateRegistry() *SupplyChainNotificationTemplateRegistry {
	return &SupplyChainNotificationTemplateRegistry{
		versions:  make(map[supplyChainNotificationTemplateVersionKey]SupplyChainNotificationTemplate),
		published: make(map[supplyChainNotificationTemplateVersionKey]bool),
		active:    make(map[supplyChainNotificationTemplateChannelKey]uint32),
		disabled:  make(map[supplyChainNotificationTemplateChannelKey]bool),
	}
}

func (registry *SupplyChainNotificationTemplateRegistry) CreateVersion(template SupplyChainNotificationTemplate) error {
	if registry == nil {
		return fmt.Errorf("%w: channel=%s version=%d nil registry", ErrSupplyChainNotificationTemplateUnknownChannel, template.Channel, template.Version)
	}
	if !validSupplyChainNotificationTemplateChannel(template.Channel) {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateUnknownChannel, template.TenantID, template.Channel, template.Version, "channel")
	}
	if template.TenantID == 0 {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, "tenant")
	}
	if template.Version == 0 {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidVersion, template.TenantID, template.Channel, template.Version, "version")
	}
	key := supplyChainNotificationTemplateVersionKey{tenantID: template.TenantID, channel: template.Channel, version: template.Version}
	if _, exists := registry.versions[key]; exists {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateDuplicateVersion, template.TenantID, template.Channel, template.Version, "duplicate")
	}
	if err := validateSupplyChainNotificationTemplate(template); err != nil {
		return err
	}
	stored := cloneSupplyChainNotificationTemplate(template)
	registry.versions[key] = stored
	return nil
}

func (registry *SupplyChainNotificationTemplateRegistry) PublishVersion(tenantID uint, channel SupplyChainNotificationTemplateChannel, version uint32) error {
	if registry == nil || !validSupplyChainNotificationTemplateChannel(channel) {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateUnknownChannel, tenantID, channel, version, "channel")
	}
	channelKey := supplyChainNotificationTemplateChannelKey{tenantID: tenantID, channel: channel}
	if registry.disabled[channelKey] {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateDisabled, tenantID, channel, version, "disabled")
	}
	versionKey := supplyChainNotificationTemplateVersionKey{tenantID: tenantID, channel: channel, version: version}
	template, exists := registry.versions[versionKey]
	if !exists || version == 0 {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateUnknownVersion, tenantID, channel, version, "publish")
	}
	if err := validateSupplyChainNotificationTemplate(template); err != nil {
		return err
	}
	fromVersion := registry.active[channelKey]
	registry.published[versionKey] = true
	registry.active[channelKey] = version
	registry.records = append(registry.records, SupplyChainNotificationTemplateReleaseRecord{
		TenantID:    tenantID,
		Channel:     channel,
		Action:      SupplyChainNotificationTemplateReleasePublish,
		FromVersion: fromVersion,
		ToVersion:   version,
	})
	return nil
}

func (registry *SupplyChainNotificationTemplateRegistry) RollbackVersion(tenantID uint, channel SupplyChainNotificationTemplateChannel, version uint32) error {
	if registry == nil || !validSupplyChainNotificationTemplateChannel(channel) {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateUnknownChannel, tenantID, channel, version, "channel")
	}
	channelKey := supplyChainNotificationTemplateChannelKey{tenantID: tenantID, channel: channel}
	if registry.disabled[channelKey] {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateDisabled, tenantID, channel, version, "disabled")
	}
	versionKey := supplyChainNotificationTemplateVersionKey{tenantID: tenantID, channel: channel, version: version}
	if version == 0 || !registry.published[versionKey] {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateUnknownVersion, tenantID, channel, version, "rollback")
	}
	fromVersion := registry.active[channelKey]
	if fromVersion == 0 {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateNotPublished, tenantID, channel, version, "rollback")
	}
	registry.active[channelKey] = version
	registry.records = append(registry.records, SupplyChainNotificationTemplateReleaseRecord{
		TenantID:    tenantID,
		Channel:     channel,
		Action:      SupplyChainNotificationTemplateReleaseRollback,
		FromVersion: fromVersion,
		ToVersion:   version,
	})
	return nil
}

func (registry *SupplyChainNotificationTemplateRegistry) DisableChannel(tenantID uint, channel SupplyChainNotificationTemplateChannel) error {
	if registry == nil || !validSupplyChainNotificationTemplateChannel(channel) {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateUnknownChannel, tenantID, channel, 0, "channel")
	}
	if tenantID == 0 {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, tenantID, channel, 0, "tenant")
	}
	registry.disabled[supplyChainNotificationTemplateChannelKey{tenantID: tenantID, channel: channel}] = true
	return nil
}

func (registry *SupplyChainNotificationTemplateRegistry) ReleaseRecords() []SupplyChainNotificationTemplateReleaseRecord {
	if registry == nil {
		return nil
	}
	records := make([]SupplyChainNotificationTemplateReleaseRecord, len(registry.records))
	copy(records, registry.records)
	return records
}

func (registry *SupplyChainNotificationTemplateRegistry) SnapshotActive(tenantID uint, channel SupplyChainNotificationTemplateChannel) (SupplyChainNotificationTemplateSnapshot, error) {
	if registry == nil || !validSupplyChainNotificationTemplateChannel(channel) {
		return SupplyChainNotificationTemplateSnapshot{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateUnknownChannel, tenantID, channel, 0, "channel")
	}
	channelKey := supplyChainNotificationTemplateChannelKey{tenantID: tenantID, channel: channel}
	if registry.disabled[channelKey] {
		return SupplyChainNotificationTemplateSnapshot{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateDisabled, tenantID, channel, 0, "disabled")
	}
	version := registry.active[channelKey]
	if version == 0 {
		return SupplyChainNotificationTemplateSnapshot{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateNotPublished, tenantID, channel, 0, "snapshot")
	}
	return registry.SnapshotVersion(tenantID, channel, version)
}

func (registry *SupplyChainNotificationTemplateRegistry) SnapshotVersion(tenantID uint, channel SupplyChainNotificationTemplateChannel, version uint32) (SupplyChainNotificationTemplateSnapshot, error) {
	if registry == nil || !validSupplyChainNotificationTemplateChannel(channel) {
		return SupplyChainNotificationTemplateSnapshot{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateUnknownChannel, tenantID, channel, version, "channel")
	}
	versionKey := supplyChainNotificationTemplateVersionKey{tenantID: tenantID, channel: channel, version: version}
	template, exists := registry.versions[versionKey]
	if !exists {
		return SupplyChainNotificationTemplateSnapshot{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateUnknownVersion, tenantID, channel, version, "snapshot")
	}
	return SupplyChainNotificationTemplateSnapshot{
		TenantID:          template.TenantID,
		Channel:           template.Channel,
		Version:           template.Version,
		Title:             template.Title,
		Body:              template.Body,
		Variables:         cloneSupplyChainNotificationVariables(template.Variables),
		SensitivityPolicy: template.SensitivityPolicy,
		RenderMode:        template.RenderMode,
	}, nil
}

func (registry *SupplyChainNotificationTemplateRegistry) PreviewVersion(
	tenantID uint,
	channel SupplyChainNotificationTemplateChannel,
	version uint32,
	viewModel SupplyChainNotificationSafeViewModel,
) (SupplyChainNotificationRenderedNotification, error) {
	if registry == nil || !validSupplyChainNotificationTemplateChannel(channel) {
		return SupplyChainNotificationRenderedNotification{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateUnknownChannel, tenantID, channel, version, "channel")
	}
	if registry.disabled[supplyChainNotificationTemplateChannelKey{tenantID: tenantID, channel: channel}] {
		return SupplyChainNotificationRenderedNotification{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateDisabled, tenantID, channel, version, "disabled")
	}
	snapshot, err := registry.SnapshotVersion(tenantID, channel, version)
	if err != nil {
		return SupplyChainNotificationRenderedNotification{}, err
	}
	return RenderSupplyChainNotificationTemplate(snapshot, viewModel)
}

func (registry *SupplyChainNotificationTemplateRegistry) RenderNotification(
	snapshot SupplyChainNotificationTemplateSnapshot,
	viewModel SupplyChainNotificationSafeViewModel,
) (SupplyChainNotificationRenderedNotification, error) {
	if registry == nil || !validSupplyChainNotificationTemplateChannel(snapshot.Channel) {
		return SupplyChainNotificationRenderedNotification{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateUnknownChannel, snapshot.TenantID, snapshot.Channel, snapshot.Version, "channel")
	}
	if registry.disabled[supplyChainNotificationTemplateChannelKey{tenantID: snapshot.TenantID, channel: snapshot.Channel}] {
		return SupplyChainNotificationRenderedNotification{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateDisabled, snapshot.TenantID, snapshot.Channel, snapshot.Version, "disabled")
	}
	return RenderSupplyChainNotificationTemplate(snapshot, viewModel)
}

func RenderSupplyChainNotificationTemplate(
	snapshot SupplyChainNotificationTemplateSnapshot,
	viewModel SupplyChainNotificationSafeViewModel,
) (SupplyChainNotificationRenderedNotification, error) {
	if err := validateSupplyChainNotificationSnapshot(snapshot); err != nil {
		return SupplyChainNotificationRenderedNotification{}, err
	}
	if !validSupplyChainNotificationViewModel(viewModel, snapshot.TenantID) {
		return SupplyChainNotificationRenderedNotification{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationViewModelInvalid, snapshot.TenantID, snapshot.Channel, snapshot.Version, "viewmodel")
	}
	fields := make(map[string]SupplyChainNotificationFieldValue, len(viewModel.Fields))
	for _, field := range viewModel.Fields {
		if !field.Authorized {
			return SupplyChainNotificationRenderedNotification{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationVariableUnauthorized, snapshot.TenantID, snapshot.Channel, snapshot.Version, field.Name)
		}
		fields[field.Name] = field
	}
	referenced := supplyChainNotificationPlaceholders(snapshot.Title + "\n" + snapshot.Body)
	schemaByName := make(map[string]SupplyChainNotificationVariableSchema, len(snapshot.Variables))
	for _, variable := range snapshot.Variables {
		schemaByName[variable.Name] = variable
	}
	for _, variable := range snapshot.Variables {
		field, exists := fields[variable.Name]
		inTemplate := referenced[variable.Name]
		if !exists {
			if variable.Required || inTemplate {
				return SupplyChainNotificationRenderedNotification{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationVariableMissing, snapshot.TenantID, snapshot.Channel, snapshot.Version, variable.Name)
			}
			continue
		}
		if err := validateSupplyChainNotificationFieldValue(snapshot, variable, field); err != nil {
			return SupplyChainNotificationRenderedNotification{}, err
		}
	}
	for name := range referenced {
		if _, declared := schemaByName[name]; !declared {
			return SupplyChainNotificationRenderedNotification{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSnapshot, snapshot.TenantID, snapshot.Channel, snapshot.Version, name)
		}
		if _, exists := fields[name]; !exists {
			return SupplyChainNotificationRenderedNotification{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationVariableMissing, snapshot.TenantID, snapshot.Channel, snapshot.Version, name)
		}
	}
	title := supplyChainNotificationReplacePlaceholders(snapshot.Title, fields)
	body := supplyChainNotificationReplacePlaceholders(snapshot.Body, fields)
	if strings.Contains(title, "{{") || strings.Contains(title, "}}") || strings.Contains(body, "{{") || strings.Contains(body, "}}") {
		return SupplyChainNotificationRenderedNotification{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSnapshot, snapshot.TenantID, snapshot.Channel, snapshot.Version, "placeholder")
	}
	if supplyChainNotificationContainsToken(title) || supplyChainNotificationContainsToken(body) {
		return SupplyChainNotificationRenderedNotification{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationTokenForbidden, snapshot.TenantID, snapshot.Channel, snapshot.Version, "token")
	}
	renderMode := supplyChainNotificationEffectiveRenderMode(snapshot.RenderMode)
	if renderMode == SupplyChainNotificationRenderModeMultipart {
		parts, partErr := supplyChainNotificationPaginateMultipart(snapshot.Channel, title, body)
		if partErr != nil {
			return SupplyChainNotificationRenderedNotification{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationBodyTooLong, snapshot.TenantID, snapshot.Channel, snapshot.Version, "parts")
		}
		return SupplyChainNotificationRenderedNotification{
			TenantID:        snapshot.TenantID,
			Channel:         snapshot.Channel,
			TemplateVersion: snapshot.Version,
			NotificationID:  viewModel.NotificationID,
			EventID:         viewModel.EventID,
			Title:           title,
			Body:            body,
			RenderMode:      SupplyChainNotificationRenderModeMultipart,
			Parts:           parts,
		}, nil
	}
	limit, _ := supplyChainNotificationChannelLimit(snapshot.Channel)
	if utf8.RuneCountInString(title)+1+utf8.RuneCountInString(body) > limit {
		return SupplyChainNotificationRenderedNotification{}, supplyChainNotificationTemplateError(ErrSupplyChainNotificationBodyTooLong, snapshot.TenantID, snapshot.Channel, snapshot.Version, "length")
	}
	return SupplyChainNotificationRenderedNotification{
		TenantID:        snapshot.TenantID,
		Channel:         snapshot.Channel,
		TemplateVersion: snapshot.Version,
		NotificationID:  viewModel.NotificationID,
		EventID:         viewModel.EventID,
		Title:           title,
		Body:            body,
		RenderMode:      SupplyChainNotificationRenderModeSingle,
	}, nil
}

func validateSupplyChainNotificationFieldValue(
	snapshot SupplyChainNotificationTemplateSnapshot,
	variable SupplyChainNotificationVariableSchema,
	field SupplyChainNotificationFieldValue,
) error {
	if field.Sensitivity != variable.Sensitivity {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationVariableUnauthorized, snapshot.TenantID, snapshot.Channel, snapshot.Version, variable.Name)
	}
	length := utf8.RuneCountInString(field.Value)
	if length == 0 || length < variable.MinLength || length > variable.MaxLength {
		if length == 0 || (variable.Required && strings.TrimSpace(field.Value) == "") {
			return supplyChainNotificationTemplateError(ErrSupplyChainNotificationVariableMissing, snapshot.TenantID, snapshot.Channel, snapshot.Version, variable.Name)
		}
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationVariableTooLong, snapshot.TenantID, snapshot.Channel, snapshot.Version, variable.Name)
	}
	if variable.Required && strings.TrimSpace(field.Value) == "" {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationVariableMissing, snapshot.TenantID, snapshot.Channel, snapshot.Version, variable.Name)
	}
	switch variable.Type {
	case SupplyChainNotificationVariableTypeString, SupplyChainNotificationVariableTypeText:
		if strings.ContainsAny(field.Value, "\x00\r") {
			return supplyChainNotificationTemplateError(ErrSupplyChainNotificationVariableTypeMismatch, snapshot.TenantID, snapshot.Channel, snapshot.Version, variable.Name)
		}
	case SupplyChainNotificationVariableTypeInteger:
		if _, err := strconv.ParseInt(field.Value, 10, 64); err != nil {
			return supplyChainNotificationTemplateError(ErrSupplyChainNotificationVariableTypeMismatch, snapshot.TenantID, snapshot.Channel, snapshot.Version, variable.Name)
		}
	case SupplyChainNotificationVariableTypeLink:
		if snapshot.SensitivityPolicy == SupplyChainNotificationSensitivityPolicyFullLead && supplyChainNotificationVariableIsFullLeadLink(variable.Name) {
			if !validSupplyChainNotificationFullLeadLinkForVariable(variable.Name, field.Value) {
				return supplyChainNotificationTemplateError(ErrSupplyChainNotificationLinkInvalid, snapshot.TenantID, snapshot.Channel, snapshot.Version, variable.Name)
			}
			break
		}
		if !validSupplyChainNotificationLink(field.Value) {
			return supplyChainNotificationTemplateError(ErrSupplyChainNotificationLinkInvalid, snapshot.TenantID, snapshot.Channel, snapshot.Version, variable.Name)
		}
	default:
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, snapshot.TenantID, snapshot.Channel, snapshot.Version, variable.Name)
	}
	return nil
}

func validateSupplyChainNotificationTemplate(template SupplyChainNotificationTemplate) error {
	if !validSupplyChainNotificationTemplateChannel(template.Channel) {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateUnknownChannel, template.TenantID, template.Channel, template.Version, "channel")
	}
	if strings.TrimSpace(template.Title) == "" || strings.TrimSpace(template.Body) == "" {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, "content")
	}
	if !supplyChainNotificationRenderModeValid(template.RenderMode) {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, "render_mode")
	}
	if len(template.Variables) == 0 {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, "variables")
	}
	seen := make(map[string]bool, len(template.Variables))
	for _, variable := range template.Variables {
		if !supplyChainNotificationVariablePattern.MatchString(variable.Name) || seen[variable.Name] || supplyChainNotificationForbiddenVariableName(variable.Name) {
			return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, variable.Name)
		}
		seen[variable.Name] = true
		maxLength := 4096
		if supplyChainNotificationVariableIsFullContent(variable.Name) {
			maxLength = supplyChainNotificationFullContentVariableMaxLength
		}
		if !validSupplyChainNotificationVariableType(variable.Type) || !validSupplyChainNotificationSensitivity(variable.Sensitivity) ||
			variable.MaxLength <= 0 || variable.MaxLength > maxLength || variable.MinLength < 0 || variable.MinLength > variable.MaxLength {
			return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, variable.Name)
		}
		if variable.Sensitivity == SupplyChainNotificationSensitivitySensitive && template.Channel != SupplyChainNotificationChannelInApp {
			return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateSensitiveVariableForbidden, template.TenantID, template.Channel, template.Version, variable.Name)
		}
	}
	usesFullContent := false
	for name := range seen {
		if supplyChainNotificationVariableIsFullContent(name) {
			usesFullContent = true
			break
		}
	}
	if usesFullContent && template.SensitivityPolicy != SupplyChainNotificationSensitivityPolicyFullLead {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, "sensitivity_policy")
	}
	combined := template.Title + "\n" + template.Body
	if !supplyChainNotificationPlaceholdersWellFormed(combined) {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, "placeholder")
	}
	referenced := supplyChainNotificationPlaceholders(combined)
	if len(referenced) == 0 {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, "placeholder")
	}
	for name := range referenced {
		if !seen[name] {
			return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, name)
		}
	}
	for name := range seen {
		if !referenced[name] {
			return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, name)
		}
	}
	if supplyChainNotificationContainsToken(template.Title) || supplyChainNotificationContainsToken(template.Body) {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTokenForbidden, template.TenantID, template.Channel, template.Version, "token")
	}
	return nil
}

func validateSupplyChainNotificationSnapshot(snapshot SupplyChainNotificationTemplateSnapshot) error {
	template := SupplyChainNotificationTemplate(snapshot)
	if template.TenantID == 0 || template.Version == 0 {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSnapshot, template.TenantID, template.Channel, template.Version, "snapshot")
	}
	if err := validateSupplyChainNotificationTemplate(template); err != nil {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSnapshot, template.TenantID, template.Channel, template.Version, err.Error())
	}
	return nil
}

func validSupplyChainNotificationViewModel(viewModel SupplyChainNotificationSafeViewModel, expectedTenantID uint) bool {
	if viewModel.TenantID == 0 || viewModel.TenantID != expectedTenantID || strings.TrimSpace(viewModel.NotificationID) == "" || strings.TrimSpace(viewModel.EventID) == "" {
		return false
	}
	seen := make(map[string]bool, len(viewModel.Fields))
	for _, field := range viewModel.Fields {
		if strings.TrimSpace(field.Name) == "" || seen[field.Name] || !validSupplyChainNotificationSensitivity(field.Sensitivity) {
			return false
		}
		if strings.ContainsAny(field.Value, "\x00") {
			return false
		}
		seen[field.Name] = true
	}
	return true
}

func supplyChainNotificationPlaceholders(content string) map[string]bool {
	matches := supplyChainNotificationPlaceholderPattern.FindAllStringSubmatch(content, -1)
	placeholders := make(map[string]bool, len(matches))
	for _, match := range matches {
		placeholders[match[1]] = true
	}
	return placeholders
}

func supplyChainNotificationPlaceholdersWellFormed(content string) bool {
	index := 0
	for index < len(content) {
		open := strings.Index(content[index:], "{{")
		closeIndex := strings.Index(content[index:], "}}")
		if open < 0 && closeIndex < 0 {
			return true
		}
		if open < 0 || closeIndex < 0 || closeIndex < open {
			return false
		}
		segment := content[index+open : index+closeIndex+2]
		location := supplyChainNotificationPlaceholderPattern.FindStringIndex(segment)
		if location == nil || location[0] != 0 || location[1] != len(segment) {
			return false
		}
		index += closeIndex + 2
	}
	return true
}

func supplyChainNotificationReplacePlaceholders(content string, fields map[string]SupplyChainNotificationFieldValue) string {
	return supplyChainNotificationPlaceholderPattern.ReplaceAllStringFunc(content, func(placeholder string) string {
		match := supplyChainNotificationPlaceholderPattern.FindStringSubmatch(placeholder)
		if len(match) != 2 {
			return placeholder
		}
		field, exists := fields[match[1]]
		if !exists {
			return placeholder
		}
		return field.Value
	})
}

func validSupplyChainNotificationLink(value string) bool {
	if value == "" || value != strings.TrimSpace(value) || strings.ContainsAny(value, "\x00\r\n\t ") {
		return false
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}
	if parsed.User != nil {
		return false
	}
	if parsed.Scheme == "" {
		if parsed.Fragment != "" || !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") || strings.Contains(value, "\\") {
			return false
		}
		if parsed.Host != "" {
			return false
		}
		if !validSupplyChainNotificationPathSegments(parsed.Path) {
			return false
		}
	} else {
		if !strings.EqualFold(parsed.Scheme, "https") || parsed.Host == "" {
			return false
		}
		if parsed.Fragment != "" {
			if !validSupplyChainNotificationFragment(parsed.Fragment) {
				return false
			}
		} else if !validSupplyChainNotificationPathSegments(parsed.Path) {
			return false
		}
	}
	return validSupplyChainNotificationQuery(parsed.Query())
}

func validSupplyChainNotificationFullLeadLink(value string) bool {
	return validSupplyChainNotificationFullLeadLinkForVariable(SupplyChainNotificationDispatchVariableDetailURL, value)
}

func supplyChainNotificationVariableIsFullLeadLink(name string) bool {
	_, exists := supplyChainNotificationFullLeadLinkFragmentPrefix(name)
	return exists
}

func supplyChainNotificationFullLeadLinkFragmentPrefix(name string) (string, bool) {
	switch name {
	case SupplyChainNotificationDispatchVariableDetailURL:
		return "/supply-chain/notifications/", true
	case SupplyChainNotificationVariableBuyerEvidenceURL, SupplyChainNotificationVariableSellerEvidenceURL:
		return "/customer360/list", true
	case SupplyChainNotificationVariableBuyerConversationURL, SupplyChainNotificationVariableSellerConversationURL:
		return "/messageHub/list", true
	default:
		return "", false
	}
}

func validSupplyChainNotificationFullLeadLinkForVariable(name string, value string) bool {
	if !validSupplyChainNotificationLink(value) {
		return false
	}
	prefix, exists := supplyChainNotificationFullLeadLinkFragmentPrefix(name)
	if !exists {
		return false
	}
	parsed, err := url.Parse(value)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Host == "" || parsed.User != nil {
		return false
	}
	if strings.HasPrefix(parsed.Fragment, "/supply-chain/notifications/") {
		return validSupplyChainNotificationFragment(parsed.Fragment)
	}
	if !strings.HasPrefix(parsed.Fragment, prefix) || !validSupplyChainNotificationFragment(parsed.Fragment) {
		return false
	}
	fragment, err := url.ParseRequestURI(parsed.Fragment)
	if err != nil || fragment.Host != "" || fragment.User != nil || !validSupplyChainNotificationPathSegments(fragment.Path) {
		return false
	}
	switch name {
	case SupplyChainNotificationVariableBuyerEvidenceURL, SupplyChainNotificationVariableSellerEvidenceURL:
		return fragment.Path == "/customer360/list"
	case SupplyChainNotificationVariableBuyerConversationURL, SupplyChainNotificationVariableSellerConversationURL:
		return fragment.Path == "/messageHub/list"
	default:
		return true
	}
}

func validSupplyChainNotificationPathSegments(path string) bool {
	for _, segment := range strings.Split(path, "/") {
		if segment == ".." || segment == "." {
			return false
		}
	}
	return true
}

func validSupplyChainNotificationQuery(query url.Values) bool {
	for key := range query {
		lowerKey := strings.ToLower(key)
		if strings.Contains(lowerKey, "token") || strings.Contains(lowerKey, "bearer") || strings.Contains(lowerKey, "secret") ||
			lowerKey == "auth" || lowerKey == "authorization" {
			return false
		}
	}
	return true
}

func validSupplyChainNotificationFragment(fragment string) bool {
	if !strings.HasPrefix(fragment, "/") || strings.ContainsAny(fragment, "\\ ") {
		return false
	}
	parsed, err := url.ParseRequestURI(fragment)
	if err != nil || parsed.Host != "" || parsed.User != nil {
		return false
	}
	if !validSupplyChainNotificationPathSegments(parsed.Path) || !validSupplyChainNotificationQuery(parsed.Query()) {
		return false
	}
	return true
}

func supplyChainNotificationContainsToken(value string) bool {
	return supplyChainNotificationBearerPattern.MatchString(value) || supplyChainNotificationTokenQueryPattern.MatchString(value)
}

func supplyChainNotificationForbiddenVariableName(name string) bool {
	lowerName := strings.ToLower(name)
	return strings.Contains(lowerName, "token") || lowerName == "authorization" || lowerName == "bearer" || lowerName == "secret"
}

func validSupplyChainNotificationTemplateChannel(channel SupplyChainNotificationTemplateChannel) bool {
	_, exists := supplyChainNotificationChannelLimit(channel)
	return exists
}

func supplyChainNotificationChannelLimit(channel SupplyChainNotificationTemplateChannel) (int, bool) {
	switch channel {
	case SupplyChainNotificationChannelInApp:
		return 4000, true
	case SupplyChainNotificationChannelFeishu:
		return 1000, true
	case SupplyChainNotificationChannelWeCom:
		return 1000, true
	case SupplyChainNotificationChannelTelegram:
		return 4096, true
	default:
		return 0, false
	}
}

func validSupplyChainNotificationVariableType(variableType SupplyChainNotificationVariableType) bool {
	switch variableType {
	case SupplyChainNotificationVariableTypeString, SupplyChainNotificationVariableTypeText, SupplyChainNotificationVariableTypeInteger, SupplyChainNotificationVariableTypeLink:
		return true
	default:
		return false
	}
}

func validSupplyChainNotificationSensitivity(sensitivity SupplyChainNotificationSensitivity) bool {
	switch sensitivity {
	case SupplyChainNotificationSensitivityPublic, SupplyChainNotificationSensitivityInternal, SupplyChainNotificationSensitivitySensitive:
		return true
	default:
		return false
	}
}

func supplyChainNotificationTemplateError(
	base error,
	tenantID uint,
	channel SupplyChainNotificationTemplateChannel,
	version uint32,
	reason string,
) error {
	return fmt.Errorf("%w: tenant=%d channel=%s version=%d reason=%s", base, tenantID, channel, version, reason)
}

const (
	supplyChainNotificationSensitivityPolicySafeTask = SupplyChainNotificationSensitivityPolicySafeTask
	supplyChainNotificationVariableBuyerSummary      = SupplyChainNotificationVariableBuyerSummary
	supplyChainNotificationVariableSellerSummary     = SupplyChainNotificationVariableSellerSummary
)

var supplyChainNotificationRuntimeVariableTypes = map[string]map[SupplyChainNotificationVariableType]bool{
	SupplyChainNotificationDispatchVariableDetailURL: {
		SupplyChainNotificationVariableTypeLink: true,
	},
	SupplyChainNotificationVariableBuyerSummary: {
		SupplyChainNotificationVariableTypeText:   true,
		SupplyChainNotificationVariableTypeString: true,
	},
	SupplyChainNotificationVariableSellerSummary: {
		SupplyChainNotificationVariableTypeText:   true,
		SupplyChainNotificationVariableTypeString: true,
	},
	SupplyChainNotificationVariableBuyerProfile: {
		SupplyChainNotificationVariableTypeText:   true,
		SupplyChainNotificationVariableTypeString: true,
	},
	SupplyChainNotificationVariableBuyerItems: {
		SupplyChainNotificationVariableTypeText:   true,
		SupplyChainNotificationVariableTypeString: true,
	},
	SupplyChainNotificationVariableSellerProfile: {
		SupplyChainNotificationVariableTypeText:   true,
		SupplyChainNotificationVariableTypeString: true,
	},
	SupplyChainNotificationVariableSellerItems: {
		SupplyChainNotificationVariableTypeText:   true,
		SupplyChainNotificationVariableTypeString: true,
	},
	SupplyChainNotificationVariableMatchSummary: {
		SupplyChainNotificationVariableTypeText:   true,
		SupplyChainNotificationVariableTypeString: true,
	},
	SupplyChainNotificationVariableBuyerLead: {
		SupplyChainNotificationVariableTypeText:   true,
		SupplyChainNotificationVariableTypeString: true,
	},
	SupplyChainNotificationVariableSellerLead: {
		SupplyChainNotificationVariableTypeText:   true,
		SupplyChainNotificationVariableTypeString: true,
	},
	SupplyChainNotificationVariableBuyerEvidenceURL: {
		SupplyChainNotificationVariableTypeLink: true,
	},
	SupplyChainNotificationVariableSellerEvidenceURL: {
		SupplyChainNotificationVariableTypeLink: true,
	},
	SupplyChainNotificationVariableBuyerConversationURL: {
		SupplyChainNotificationVariableTypeLink: true,
	},
	SupplyChainNotificationVariableSellerConversationURL: {
		SupplyChainNotificationVariableTypeLink: true,
	},
}

func supplyChainNotificationVariableIsFullContent(name string) bool {
	switch name {
	case SupplyChainNotificationVariableBuyerProfile, SupplyChainNotificationVariableBuyerItems,
		SupplyChainNotificationVariableSellerProfile, SupplyChainNotificationVariableSellerItems,
		SupplyChainNotificationVariableMatchSummary,
		SupplyChainNotificationVariableBuyerLead, SupplyChainNotificationVariableSellerLead,
		SupplyChainNotificationVariableBuyerEvidenceURL, SupplyChainNotificationVariableSellerEvidenceURL,
		SupplyChainNotificationVariableBuyerConversationURL, SupplyChainNotificationVariableSellerConversationURL:
		return true
	default:
		return false
	}
}

func supplyChainNotificationRenderModeValid(renderMode string) bool {
	switch strings.TrimSpace(renderMode) {
	case "", SupplyChainNotificationRenderModeSingle, SupplyChainNotificationRenderModeMultipart:
		return true
	default:
		return false
	}
}

func supplyChainNotificationEffectiveRenderMode(renderMode string) string {
	if strings.TrimSpace(renderMode) == SupplyChainNotificationRenderModeMultipart {
		return SupplyChainNotificationRenderModeMultipart
	}
	return SupplyChainNotificationRenderModeSingle
}

func supplyChainNotificationRuntimeVariableTypeAllowed(name string, variableType SupplyChainNotificationVariableType) bool {
	allowedTypes, exists := supplyChainNotificationRuntimeVariableTypes[name]
	return exists && allowedTypes[variableType]
}

func supplyChainNotificationRuntimeFieldValues(
	detailURL string,
	buyerSummary string,
	sellerSummary string,
	variables []SupplyChainNotificationVariableSchema,
) []SupplyChainNotificationFieldValue {
	runtimeValues := map[string]string{
		SupplyChainNotificationDispatchVariableDetailURL: detailURL,
		SupplyChainNotificationVariableBuyerSummary:      buyerSummary,
		SupplyChainNotificationVariableSellerSummary:     sellerSummary,
	}
	return supplyChainNotificationRuntimeFieldValuesAll(runtimeValues, variables)
}

func supplyChainNotificationRuntimeFieldValuesAll(
	runtimeValues map[string]string,
	variables []SupplyChainNotificationVariableSchema,
) []SupplyChainNotificationFieldValue {
	fields := make([]SupplyChainNotificationFieldValue, 0, len(variables))
	for _, variable := range variables {
		value, exists := runtimeValues[variable.Name]
		if !exists {
			continue
		}
		fields = append(fields, SupplyChainNotificationFieldValue{
			Name: variable.Name, Value: value, Sensitivity: variable.Sensitivity, Authorized: true,
		})
	}
	return fields
}

func validateSupplyChainNotificationRuntimeTemplate(template SupplyChainNotificationTemplate, sensitivityPolicy string) error {
	if template.TenantID == 0 {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, "tenant")
	}
	if template.Version == 0 {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidVersion, template.TenantID, template.Channel, template.Version, "version")
	}
	policy := strings.TrimSpace(sensitivityPolicy)
	if policy != SupplyChainNotificationSensitivityPolicySafeTask && policy != SupplyChainNotificationSensitivityPolicyFullLead {
		return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, "sensitivity_policy")
	}
	template.SensitivityPolicy = policy
	if err := validateSupplyChainNotificationTemplate(template); err != nil {
		return err
	}
	for _, variable := range template.Variables {
		if !supplyChainNotificationRuntimeVariableTypeAllowed(variable.Name, variable.Type) {
			return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, variable.Name)
		}
		if policy == SupplyChainNotificationSensitivityPolicySafeTask && supplyChainNotificationVariableIsFullContent(variable.Name) {
			return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, variable.Name)
		}
	}
	fields := make([]SupplyChainNotificationFieldValue, 0, len(template.Variables))
	for _, variable := range template.Variables {
		exampleValue, exists := supplyChainNotificationRuntimeExampleValue(variable, policy)
		if !exists {
			return supplyChainNotificationTemplateError(ErrSupplyChainNotificationTemplateInvalidSchema, template.TenantID, template.Channel, template.Version, variable.Name)
		}
		fields = append(fields, SupplyChainNotificationFieldValue{
			Name: variable.Name, Value: exampleValue, Sensitivity: variable.Sensitivity, Authorized: true,
		})
	}
	_, err := RenderSupplyChainNotificationTemplate(SupplyChainNotificationTemplateSnapshot{
		TenantID: template.TenantID, Channel: template.Channel, Version: template.Version,
		Title: template.Title, Body: template.Body, Variables: cloneSupplyChainNotificationVariables(template.Variables),
		SensitivityPolicy: policy, RenderMode: supplyChainNotificationEffectiveRenderMode(template.RenderMode),
	}, SupplyChainNotificationSafeViewModel{
		TenantID: template.TenantID, NotificationID: "template-validation", EventID: "template-validation", Fields: fields,
	})
	return err
}

func supplyChainNotificationRuntimeExampleValue(variable SupplyChainNotificationVariableSchema, policy string) (string, bool) {
	length := variable.MinLength
	if length < 1 {
		length = 1
	}
	if length > variable.MaxLength {
		return "", false
	}
	switch variable.Type {
	case SupplyChainNotificationVariableTypeLink:
		if policy == SupplyChainNotificationSensitivityPolicyFullLead {
			switch variable.Name {
			case SupplyChainNotificationVariableBuyerEvidenceURL, SupplyChainNotificationVariableSellerEvidenceURL:
				return "https://example.com/#/customer360/list?id=template-validation&tab=communications", true
			case SupplyChainNotificationVariableBuyerConversationURL, SupplyChainNotificationVariableSellerConversationURL:
				return "https://example.com/#/messageHub/list?account_id=template-validation&conversation_id=template-validation&sender_id=template-validation", true
			default:
				return "https://example.com/#/supply-chain/notifications/template-validation/recipients/1", true
			}
		}
		return "/" + strings.Repeat("a", length-1), true
	case SupplyChainNotificationVariableTypeText, SupplyChainNotificationVariableTypeString:
		return strings.Repeat("a", length), true
	default:
		return "", false
	}
}

func cloneSupplyChainNotificationTemplate(template SupplyChainNotificationTemplate) SupplyChainNotificationTemplate {
	return SupplyChainNotificationTemplate{
		TenantID:          template.TenantID,
		Channel:           template.Channel,
		Version:           template.Version,
		Title:             template.Title,
		Body:              template.Body,
		Variables:         cloneSupplyChainNotificationVariables(template.Variables),
		SensitivityPolicy: template.SensitivityPolicy,
		RenderMode:        template.RenderMode,
	}
}

func cloneSupplyChainNotificationVariables(variables []SupplyChainNotificationVariableSchema) []SupplyChainNotificationVariableSchema {
	cloned := make([]SupplyChainNotificationVariableSchema, len(variables))
	copy(cloned, variables)
	return cloned
}
