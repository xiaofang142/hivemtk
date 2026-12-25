package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/httpclient"
	"hivemtk-user/internal/pkg/utils/logger"
)

type NotifyIdentityOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type NotifyIdentityChannelOptions struct {
	Options   []NotifyIdentityOption `json:"options"`
	Available bool                   `json:"available"`
	Reason    string                 `json:"reason,omitempty"`
}

type EmployeeNotifyIdentityOptions struct {
	Channels map[string]NotifyIdentityChannelOptions `json:"channels"`
}

func emptyNotifyIdentityChannelOptions(reason string) NotifyIdentityChannelOptions {
	return NotifyIdentityChannelOptions{Options: []NotifyIdentityOption{}, Available: false, Reason: reason}
}

func (s *EmployeeNotifyService) GetIdentityOptions(ctx context.Context) (*EmployeeNotifyIdentityOptions, error) {
	return s.GetIdentityOptionsWithSenders(ctx, map[string]uint{})
}

func (s *EmployeeNotifyService) GetSelfIdentityOptions(ctx context.Context, userID uint) (*EmployeeNotifyIdentityOptions, error) {
	pref, err := s.prefs.GetPreference(ctx, userID)
	if err != nil {
		return nil, err
	}
	bindings := map[string]uint{}
	if pref != nil {
		for code, id := range model.EmployeeNotifySenderBindings(pref) {
			bindings[code] = id
		}
	}
	return s.GetIdentityOptionsWithSenders(ctx, bindings)
}

func (s *EmployeeNotifyService) GetIdentityOptionsWithSenders(ctx context.Context, senderBindings map[string]uint) (*EmployeeNotifyIdentityOptions, error) {
	senders, err := s.tenantSenderMap(ctx)
	if err != nil {
		return nil, err
	}
	systemUsers, _, err := s.users.List(ctx, 1, 200)
	if err != nil {
		return nil, err
	}
	normalizedBindings := make(map[string]uint, len(senderBindings))
	for code, id := range senderBindings {
		if id == 0 {
			continue
		}
		normalizedBindings[normalizeLeadNotifyChannel(code)] = id
	}
	result := &EmployeeNotifyIdentityOptions{Channels: map[string]NotifyIdentityChannelOptions{}}
	for _, code := range notificationExternalChannelCodes() {
		normalized, adapter, ok := notificationChannelAdapterOf(code)
		if !ok {
			continue
		}
		options, optionErr := adapter.identityOptions(ctx, s, normalized, normalizedBindings[normalized], senders[normalized], systemUsers)
		if optionErr != nil {
			return nil, optionErr
		}
		result.Channels[normalized] = options
	}
	return result, nil
}

func (s *EmployeeNotifyService) selectWeComAccount(ctx context.Context, overrideID uint, sender *model.TenantNotifySender) (*model.AdapterAccount, error) {
	accounts, err := s.prefs.ListWeComAccounts(ctx)
	if err != nil {
		return nil, err
	}
	var fallback *model.AdapterAccount
	for i := range accounts {
		account := &accounts[i]
		if !leadNotifyWeComCredentialReady(account) || account.Status != 1 {
			continue
		}
		if overrideID > 0 {
			if account.ID == overrideID {
				return account, nil
			}
			continue
		}
		if sender != nil && sender.PlatformAccountID == account.ID {
			return account, nil
		}
		if fallback == nil {
			fallback = account
		}
	}
	return fallback, nil
}

func (s *EmployeeNotifyService) selectFeishuAccount(ctx context.Context, overrideID uint, sender *model.TenantNotifySender) (*model.AdapterAccount, error) {
	accounts, err := s.prefs.ListFeishuAccounts(ctx)
	if err != nil {
		return nil, err
	}
	var fallback *model.AdapterAccount
	for i := range accounts {
		account := &accounts[i]
		if !leadNotifyFeishuCredentialReady(account) || account.Status != 1 {
			continue
		}
		if overrideID > 0 {
			if account.ID == overrideID {
				return account, nil
			}
			continue
		}
		if sender != nil && sender.PlatformAccountID == account.ID {
			return account, nil
		}
		if fallback == nil {
			fallback = account
		}
	}
	return fallback, nil
}

func (s *EmployeeNotifyService) weComIdentityOptions(ctx context.Context, overrideID uint, sender *model.TenantNotifySender) NotifyIdentityChannelOptions {
	account, err := s.selectWeComAccount(ctx, overrideID, sender)
	if err != nil {
		logger.Warnf("[employee-notify] 读取企业微信发送应用失败: %v", err)
		return emptyNotifyIdentityChannelOptions("读取企业微信发送应用失败，可手动输入 userid")
	}
	if account == nil {
		return emptyNotifyIdentityChannelOptions("未配置可用的企业微信发送应用，可手动输入 userid")
	}
	requestCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	options, err := fetchWeComDirectoryOptions(requestCtx, account)
	if err != nil {
		logger.Warnf("[employee-notify] 读取企业微信通讯录失败 account=%d: %v", account.ID, err)
		return emptyNotifyIdentityChannelOptions("企业微信通讯录读取失败，可手动输入 userid")
	}
	return NotifyIdentityChannelOptions{Options: options, Available: true}
}

func fetchWeComDirectoryOptions(ctx context.Context, account *model.AdapterAccount) ([]NotifyIdentityOption, error) {
	if strings.TrimSpace(account.CorpID) == "" {
		return nil, fmt.Errorf("corp_id empty")
	}
	token := strings.TrimSpace(account.AccessToken)
	if token == "" || !account.TokenExpires.After(time.Now()) {
		secret := strings.TrimSpace(account.AgentSecret)
		if secret == "" {
			secret = strings.TrimSpace(account.CorpSecret)
		}
		if secret == "" {
			return nil, fmt.Errorf("wecom secret empty")
		}
		params := url.Values{}
		params.Set("corpid", strings.TrimSpace(account.CorpID))
		params.Set("corpsecret", secret)
		var payload struct {
			ErrCode     int    `json:"errcode"`
			ErrMsg      string `json:"errmsg"`
			AccessToken string `json:"access_token"`
		}
		if err := getJSON(ctx, "https://qyapi.weixin.qq.com/cgi-bin/gettoken?"+params.Encode(), &payload); err != nil {
			return nil, err
		}
		if payload.ErrCode != 0 {
			return nil, fmt.Errorf("wecom gettoken errcode=%d errmsg=%s", payload.ErrCode, payload.ErrMsg)
		}
		token = strings.TrimSpace(payload.AccessToken)
		if token == "" {
			return nil, fmt.Errorf("wecom access_token empty")
		}
	}
	query := url.Values{}
	query.Set("access_token", token)
	query.Set("department_id", "1")
	query.Set("fetch_child", "1")
	var payload struct {
		ErrCode  int    `json:"errcode"`
		ErrMsg   string `json:"errmsg"`
		UserList []struct {
			UserID string `json:"userid"`
			Name   string `json:"name"`
		} `json:"userlist"`
	}
	if err := getJSON(ctx, "https://qyapi.weixin.qq.com/cgi-bin/user/list?"+query.Encode(), &payload); err != nil {
		return nil, err
	}
	if payload.ErrCode != 0 {
		return nil, fmt.Errorf("wecom user/list errcode=%d errmsg=%s", payload.ErrCode, payload.ErrMsg)
	}
	return buildIdentityOptionsFromDirectory(func(add func(value, label string)) {
		for _, member := range payload.UserList {
			value := strings.TrimSpace(member.UserID)
			if value == "" {
				continue
			}
			add(value, formatNotifyIdentityLabel(strings.TrimSpace(member.Name), value))
		}
	}), nil
}

func (s *EmployeeNotifyService) feishuIdentityOptions(ctx context.Context, overrideID uint, sender *model.TenantNotifySender, users []*model.SystemUser) NotifyIdentityChannelOptions {
	userNames := map[string]string{}
	for _, user := range users {
		if user == nil {
			continue
		}
		openID := strings.TrimSpace(model.SystemUserNotifyIdentity(user, channelgroup.CodeFeishu))
		if openID == "" {
			continue
		}
		name := strings.TrimSpace(user.RealName)
		if name == "" {
			name = strings.TrimSpace(user.Username)
		}
		if name != "" {
			userNames[openID] = name
		}
	}
	account, err := s.selectFeishuAccount(ctx, overrideID, sender)
	if err != nil {
		logger.Warnf("[employee-notify] 读取飞书发送应用失败: %v", err)
		return emptyNotifyIdentityChannelOptions("读取飞书发送应用失败，可手动输入 open_id")
	}
	if account == nil {
		return emptyNotifyIdentityChannelOptions("未配置可用的飞书发送应用，可手动输入 open_id")
	}
	requestCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	options, err := fetchFeishuDirectoryOptions(requestCtx, account, userNames)
	if err != nil {
		logger.Warnf("[employee-notify] 读取飞书通讯录失败 account=%d: %v", account.ID, err)
		return emptyNotifyIdentityChannelOptions("飞书通讯录读取失败，可手动输入 open_id")
	}
	return NotifyIdentityChannelOptions{Options: options, Available: true}
}

func fetchFeishuDirectoryOptions(ctx context.Context, account *model.AdapterAccount, userNames map[string]string) ([]NotifyIdentityOption, error) {
	if strings.TrimSpace(account.AppID) == "" || strings.TrimSpace(account.AppSecret) == "" {
		return nil, fmt.Errorf("feishu credential empty")
	}
	token := strings.TrimSpace(account.AccessToken)
	if token == "" || account.TokenExpires == nil || !account.TokenExpires.After(time.Now()) {
		fetchedToken, err := fetchFeishuTenantToken(ctx, account)
		if err != nil {
			return nil, err
		}
		if fetchedToken == "" {
			return nil, fmt.Errorf("feishu tenant token empty")
		}
		token = fetchedToken
	}
	return fetchFeishuContactOptions(ctx, token, userNames)
}

func fetchFeishuTenantToken(ctx context.Context, account *model.AdapterAccount) (string, error) {
	body, err := json.Marshal(map[string]string{
		"app_id":     strings.TrimSpace(account.AppID),
		"app_secret": strings.TrimSpace(account.AppSecret),
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://open.feishu.cn/open-apis/auth/v3/tenant_access_token/internal", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := httpclient.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("feishu token http status=%d", resp.StatusCode)
	}
	var payload struct {
		Code              int    `json:"code"`
		Msg               string `json:"msg"`
		TenantAccessToken string `json:"tenant_access_token"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", err
	}
	if payload.Code != 0 {
		return "", fmt.Errorf("feishu token code=%d msg=%s", payload.Code, payload.Msg)
	}
	return strings.TrimSpace(payload.TenantAccessToken), nil
}

func fetchFeishuContactOptions(ctx context.Context, token string, userNames map[string]string) ([]NotifyIdentityOption, error) {
	type feishuDepartmentUser struct {
		OpenID string `json:"open_id"`
		Name   string `json:"name"`
	}
	collected := make([]feishuDepartmentUser, 0)
	pageToken := ""
	for page := 0; page < 20; page++ {
		query := url.Values{}
		query.Set("department_id", "0")
		query.Set("user_id_type", "open_id")
		query.Set("page_size", "50")
		if pageToken != "" {
			query.Set("page_token", pageToken)
		}
		var payload struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
			Data struct {
				Items []struct {
					OpenID string `json:"open_id"`
					Name   string `json:"name"`
				} `json:"items"`
				HasMore   bool   `json:"has_more"`
				PageToken string `json:"page_token"`
			} `json:"data"`
		}
		if err := getJSONWithHeader(ctx, "https://open.feishu.cn/open-apis/contact/v3/users/find_by_department?"+query.Encode(), map[string]string{"Authorization": "Bearer " + token}, &payload); err != nil {
			return nil, err
		}
		if payload.Code != 0 {
			return nil, fmt.Errorf("feishu contact code=%d msg=%s", payload.Code, payload.Msg)
		}
		for _, item := range payload.Data.Items {
			collected = append(collected, feishuDepartmentUser{OpenID: strings.TrimSpace(item.OpenID), Name: strings.TrimSpace(item.Name)})
		}
		if !payload.Data.HasMore || strings.TrimSpace(payload.Data.PageToken) == "" {
			break
		}
		pageToken = strings.TrimSpace(payload.Data.PageToken)
	}
	return buildIdentityOptionsFromDirectory(func(add func(value, label string)) {
		for _, member := range collected {
			if member.OpenID == "" {
				continue
			}
			name := member.Name
			if name == "" {
				name = userNames[member.OpenID]
			}
			add(member.OpenID, formatNotifyIdentityLabel(name, member.OpenID))
		}
	}), nil
}

func (s *EmployeeNotifyService) telegramIdentityOptions(ctx context.Context) (NotifyIdentityChannelOptions, error) {
	gates, err := s.prefs.ListGroupGatePolicys(ctx)
	if err != nil {
		return NotifyIdentityChannelOptions{}, err
	}
	members, err := s.prefs.ListAuthorizedGroupGateMembers(ctx)
	if err != nil {
		return NotifyIdentityChannelOptions{}, err
	}
	options := buildIdentityOptionsFromDirectory(func(add func(value, label string)) {
		for _, gate := range gates {
			value := strings.TrimSpace(gate.ChatID)
			if value == "" {
				continue
			}
			title := strings.TrimSpace(gate.ChatTitle)
			if title == "" {
				title = "Telegram 群组"
			}
			add(value, formatNotifyIdentityLabel(title, value))
		}
		for _, member := range members {
			value := strings.TrimSpace(member.UserID)
			if value == "" {
				continue
			}
			name := strings.TrimSpace(member.FullName)
			username := strings.TrimPrefix(strings.TrimSpace(member.Username), "@")
			switch {
			case name != "" && username != "":
				name = fmt.Sprintf("%s (@%s)", name, username)
			case name == "" && username != "":
				name = "@" + username
			}
			add(value, formatNotifyIdentityLabel(name, value))
		}
	})
	return NotifyIdentityChannelOptions{Options: options, Available: true}, nil
}

func formatNotifyIdentityLabel(name, value string) string {
	if strings.TrimSpace(name) == "" {
		return value
	}
	return fmt.Sprintf("%s（%s）", strings.TrimSpace(name), value)
}

func buildIdentityOptionsFromDirectory(appendOptions func(add func(value, label string))) []NotifyIdentityOption {
	seen := map[string]bool{}
	options := make([]NotifyIdentityOption, 0)
	appendOptions(func(value, label string) {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			return
		}
		seen[value] = true
		if strings.TrimSpace(label) == "" {
			label = value
		}
		options = append(options, NotifyIdentityOption{Value: value, Label: label})
	})
	sort.Slice(options, func(i, j int) bool { return options[i].Value < options[j].Value })
	return options
}

func getJSON(ctx context.Context, endpoint string, target any) error {
	return getJSONWithHeader(ctx, endpoint, nil, target)
}

func getJSONWithHeader(ctx context.Context, endpoint string, headers map[string]string, target any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := httpclient.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("http status=%d endpoint=%s", resp.StatusCode, sanitizeEndpointForLog(endpoint))
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return err
	}
	return nil
}

func sanitizeEndpointForLog(endpoint string) string {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return ""
	}
	return parsed.Scheme + "://" + parsed.Host + parsed.Path
}
