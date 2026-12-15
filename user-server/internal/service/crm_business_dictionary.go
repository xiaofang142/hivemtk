package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"hivemtk-user/internal/model"
)

const (
	CRMDictIndustry            = "crm_industry"
	CRMDictBusinessType        = "crm_business_type"
	CRMDictRequirementCategory = "crm_requirement_category"
)

type crmBusinessDictReader interface {
	GetDictionary(ctx context.Context, parent string) ([]model.Dictionary, []model.DictionaryTransition, error)
}

var ErrCRMClassification = errors.New("业务分类已停用或存在歧义")

func crmClassificationItem(ctx context.Context, reader crmBusinessDictReader, parent, value string) (model.Dictionary, error) {
	if reader == nil {
		reader = NewSeedOnlyDictionaryService()
	}
	items, _, err := reader.GetDictionary(ctx, parent)
	if err != nil {
		return model.Dictionary{}, err
	}
	var match model.Dictionary
	for _, item := range items {
		if item.Code == "" || (!strings.EqualFold(value, item.Code) && !strings.EqualFold(value, strings.TrimSpace(item.Name))) {
			continue
		}
		if match.Code != "" && match.Code != item.Code {
			return model.Dictionary{}, ErrCRMClassification
		}
		match = item
	}
	return match, nil
}

func NormalizeCRMClassification(ctx context.Context, reader crmBusinessDictReader, parent, value, previous string) (string, error) {
	if value == previous {
		return previous, nil
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	item, err := crmClassificationItem(ctx, reader, parent, value)
	if err != nil || item.Code == "" {
		return value, err
	}
	if !item.Enabled {
		return "", ErrCRMClassification
	}
	return item.Code, nil
}

func CRMIndustryFilterValues(ctx context.Context, reader crmBusinessDictReader, value string) ([]string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	item, err := crmClassificationItem(ctx, reader, CRMDictIndustry, value)
	if err != nil {
		return nil, err
	}
	if item.Code == "" {
		return []string{value}, nil
	}
	values := []string{item.Code}
	if item.Name != "" && item.Name != item.Code {
		values = append(values, item.Name)
	}
	return values, nil
}

func CRMDisabledDictCodes(ctx context.Context, reader crmBusinessDictReader, parent string) (map[string]bool, error) {
	if reader == nil {
		return nil, errors.New("业务字典服务未装配")
	}
	items, _, err := reader.GetDictionary(ctx, parent)
	if err != nil {
		return nil, fmt.Errorf("读取业务字典 %s 失败: %w", parent, err)
	}
	disabled := make(map[string]bool)
	seen := make(map[string]bool)
	for _, it := range items {
		if it.Code == "" || seen[it.Code] {
			continue
		}
		seen[it.Code] = true
		if !it.Enabled {
			disabled[it.Code] = true
			if it.Name != "" {
				disabled[it.Name] = true
			}
		}
	}
	return disabled, nil
}

func CRMValidateDictValue(field, code string, disabled map[string]bool) error {
	for key, blocked := range disabled {
		if blocked && strings.EqualFold(key, strings.TrimSpace(code)) {
			return fmt.Errorf("%s 使用了已停用的字典值 %q", field, code)
		}
	}
	return nil
}

func CRMValidateRowDicts(row CustomerImportRow, industryDisabled, businessTypeDisabled, requirementDisabled map[string]bool) error {
	if err := CRMValidateDictValue("行业", row.Industry, industryDisabled); err != nil {
		return err
	}
	if err := CRMValidateDictValue("业务类型", row.BusinessType, businessTypeDisabled); err != nil {
		return err
	}
	return CRMValidateDictValue("需求分类", row.RequirementCategory, requirementDisabled)
}
