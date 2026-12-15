package service

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"text/template"
	"unicode/utf8"

	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"github.com/google/uuid"
)

type WhatsAppConfirmedSender struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	PhoneID string    `json:"phone_id"`
}

type WhatsAppConfirmedRecipient struct {
	LeadID  string `json:"lead_id"`
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	Company string `json:"company"`
}

type WhatsAppConfirmedRequest struct {
	ConfirmationID  uuid.UUID                    `json:"confirmation_id"`
	TenantID        string                       `json:"tenant_id"`
	UserID          string                       `json:"user_id"`
	AccountID       uuid.UUID                    `json:"account_id"`
	SenderName      string                       `json:"sender_name"`
	SenderPhoneID   string                       `json:"sender_phone_id"`
	TemplateID      string                       `json:"template_id"`
	TemplateName    string                       `json:"template_name"`
	TemplateContent string                       `json:"template_content"`
	Recipients      []WhatsAppConfirmedRecipient `json:"recipients"`
}

type WhatsAppTextSender interface {
	SendTextMessage(context.Context, uuid.UUID, string, string) (string, error)
}

func WhatsAppSendOutcome(receipt string, err error) string {
	if err == nil && strings.TrimSpace(receipt) != "" {
		return "sent"
	}
	var rejected *core.APIError
	var pacing *ChannelError
	if errors.Is(err, ErrWhatsAppProviderUnsupported) ||
		(errors.As(err, &pacing) && pacing.Category == CategoryRateLimited) ||
		(errors.As(err, &rejected) && rejected.Channel == "whatsapp" && rejected.StatusCode >= 400 &&
			rejected.StatusCode < 500 && rejected.StatusCode != 408 && rejected.Code != "") {
		return "failed"
	}
	return "uncertain"
}

type confirmedWhatsAppAccount struct {
	repository.WhatsappRepository
	account model.WhatsappAccount
}

func (snapshot confirmedWhatsAppAccount) GetAccount(ctx context.Context, id uuid.UUID) (*model.WhatsappAccount, error) {
	tenantID, bound := tenant.FromContext(ctx)
	if !bound || tenant.IsSystemScope(ctx) || id != snapshot.account.ID {
		return nil, ErrWhatsAppProviderUnsupported
	}
	if _, available := WhatsAppSenderOption(tenantID, &snapshot.account); !available {
		return nil, ErrWhatsAppProviderUnsupported
	}
	return &snapshot.account, nil
}

func (s WhatsappService) WithConfirmedAccount(account model.WhatsappAccount) WhatsAppTextSender {
	s.repo = confirmedWhatsAppAccount{WhatsappRepository: s.repo, account: account}
	return &s
}

func WhatsAppSenderOption(tenantID uint, account *model.WhatsappAccount) (WhatsAppConfirmedSender, bool) {
	if tenantID == 0 || account == nil || account.TenantID != tenantID || account.ID == uuid.Nil ||
		account.Type != "cloud" || strings.TrimSpace(account.Token) == "" || strings.TrimSpace(account.PhoneID) == "" ||
		(account.Status != model.WhatsappStatusOnline && account.Status != model.WhatsappStatusPending) {
		return WhatsAppConfirmedSender{}, false
	}
	return WhatsAppConfirmedSender{ID: account.ID, Name: account.Name, PhoneID: account.PhoneID}, true
}

func (request WhatsAppConfirmedRequest) Sender() WhatsAppConfirmedSender {
	return WhatsAppConfirmedSender{ID: request.AccountID, Name: request.SenderName, PhoneID: request.SenderPhoneID}
}

var confirmedWhatsAppPhone = regexp.MustCompile(`^\+?[1-9][0-9]{6,14}$`)
var confirmedWhatsAppVariable = regexp.MustCompile(`\{\{[ \t\r\n]*\.(name|phone|email|company|source)[ \t\r\n]*\}\}`)

func (request WhatsAppConfirmedRequest) ValidTargets() bool {
	if request.ConfirmationID == uuid.Nil || request.AccountID == uuid.Nil || strings.TrimSpace(request.SenderPhoneID) == "" ||
		strings.TrimSpace(request.TemplateID) == "" || strings.TrimSpace(request.TemplateContent) == "" ||
		len(request.Recipients) == 0 || len(request.Recipients) > 1000 {
		return false
	}
	ids := make(map[string]bool, len(request.Recipients))
	phones := make(map[string]bool, len(request.Recipients))
	for _, recipient := range request.Recipients {
		number := strings.TrimPrefix(recipient.Phone, "+")
		if strings.TrimSpace(recipient.LeadID) == "" || ids[recipient.LeadID] || phones[number] || !confirmedWhatsAppPhone.MatchString(recipient.Phone) {
			return false
		}
		ids[recipient.LeadID], phones[number] = true, true
	}
	return true
}

func (request WhatsAppConfirmedRequest) PrepareMessages(tenantID uint, account *model.WhatsappAccount, messageTemplate *model.WhatsappMessageTemplate, clues []*model.Clue) ([]model.QueuedMessage, bool) {
	sender, available := WhatsAppSenderOption(tenantID, account)
	if !available || sender != request.Sender() || messageTemplate == nil || messageTemplate.TenantID != tenantID ||
		!messageTemplate.IsActive || messageTemplate.ID != request.TemplateID || messageTemplate.Name != request.TemplateName ||
		messageTemplate.Content != request.TemplateContent || len(request.Recipients) != len(clues) {
		return nil, false
	}
	literal := confirmedWhatsAppVariable.ReplaceAllString(messageTemplate.Content, "")
	if strings.Contains(literal, "{{") || strings.Contains(literal, "}}") || utf8.RuneCountInString(messageTemplate.Content) > 4096 {
		return nil, false
	}
	parsed, err := template.New("message").Option("missingkey=error").Parse(messageTemplate.Content)
	if err != nil {
		return nil, false
	}
	byID := make(map[string]*model.Clue, len(clues))
	for _, clue := range clues {
		if clue == nil || clue.TenantID != tenantID || clue.IsGroup || clue.ConversationType == "group" ||
			clue.Status == "archived" || clue.ArchivedAt != nil || clue.DeletedAt.Valid || byID[clue.ID] != nil {
			return nil, false
		}
		byID[clue.ID] = clue
	}
	messages := make([]model.QueuedMessage, 0, len(clues))
	for _, recipient := range request.Recipients {
		clue := byID[recipient.LeadID]
		if clue == nil || clue.Name != recipient.Name || strings.TrimSpace(clue.Account) != recipient.Phone || clue.Address != recipient.Company {
			return nil, false
		}
		var text strings.Builder
		err := parsed.Execute(&text, map[string]string{
			"name": recipient.Name, "phone": recipient.Phone, "company": recipient.Company, "email": "", "source": "whatsapp",
		})
		if err != nil || strings.TrimSpace(text.String()) == "" || utf8.RuneCountInString(text.String()) > 4096 {
			return nil, false
		}
		messages = append(messages, model.QueuedMessage{
			LeadID: recipient.LeadID, PhoneNumber: recipient.Phone, TemplateID: messageTemplate.ID, Content: text.String(),
		})
	}
	return messages, true
}
