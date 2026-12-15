package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

func (row CustomerExportRow) fieldValues() map[string]string {
	return map[string]string{
		"id": row.ID, "name": row.Name, "phone": row.Phone, "email": row.Email,
		"industry": row.Industry, "source_account_id": row.SourceAccountID, "owner_user_id": row.OwnerUserID,
		"tags": row.Tags, "business_type": row.BusinessType, "requirement_category": row.RequirementCategory,
		"company_id": row.CompanyID, "source_channel": row.SourceChannel,
	}
}

func (result *CustomerExportResult) fileContent(format string, fields []string) ([]byte, error) {
	if format == "json" {
		rows := make([]map[string]string, 0, len(result.Rows))
		for _, row := range result.Rows {
			values := row.fieldValues()
			selected := make(map[string]string, len(fields))
			for _, field := range fields {
				selected[field] = values[field]
			}
			rows = append(rows, selected)
		}
		return json.Marshal(map[string]any{"job_id": result.JobID, "rows": rows, "total": result.Total, "sensitive_masked": result.SensitiveMasked})
	}
	if format != "csv" {
		return nil, ErrCustomerExportInvalid
	}
	var buffer bytes.Buffer
	buffer.WriteString("\uFEFF")
	writer := csv.NewWriter(&buffer)
	if err := writer.Write(fields); err != nil {
		return nil, err
	}
	for _, row := range result.Rows {
		values := row.fieldValues()
		selected := make([]string, len(fields))
		for i, field := range fields {
			selected[i] = values[field]
		}
		if err := writer.Write(selected); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	return buffer.Bytes(), writer.Error()
}

func (s *CustomerImportExportService) ExportCustomerFile(ctx context.Context, scope CustomerDataScope, params url.Values, reader crmBusinessDictReader) (*ExportJobSnapshot, error) {
	query, format, err := customerFileQuery(ctx, params, reader)
	if err != nil {
		RecordCRMAction(ctx, scope, "customer_export", "customer_export_job", "", false, "导出参数或筛选条件无效")
		return nil, err
	}
	return s.CreateExportJob(ctx, scope, scope.UserID, "", query, format, nil, 500)
}

func customerFileQuery(ctx context.Context, params url.Values, reader crmBusinessDictReader) (ExportQuery, string, error) {
	query := ExportQuery{EntityType: "customer"}
	format := strings.ToLower(strings.TrimSpace(params.Get("format")))
	if format == "" {
		format = "json"
	}
	filters := make(map[string]string)
	for _, key := range []string{"entity_type", "entity_types", "entity", "type", "format", "source_account_id", "owner_user_id", "company_id", "industry", "tag", "business_type", "requirement_category", "keyword"} {
		if len(params[key]) > 1 || params.Has(key+"[]") {
			return query, format, ErrCustomerExportInvalid
		}
		filters[key] = strings.TrimSpace(params.Get(key))
	}
	for _, key := range []string{"entity_type", "entity_types", "type", "entity"} {
		if !CustomerTransferSupported(params.Get(key), format, "") {
			return query, format, ErrCustomerExportInvalid
		}
	}
	if params.Has("source_account_ids") || params.Has("source_account_ids[]") || strings.Contains(filters["source_account_id"], ",") || params.Has("source_account_id") && filters["source_account_id"] == "" {
		return query, format, ErrCustomerExportInvalid
	}
	for _, value := range append(params["fields"], params["fields[]"]...) {
		if strings.TrimSpace(value) == "" {
			continue
		}
		query.Fields = append(query.Fields, strings.Split(value, ",")...)
	}
	filter, err := crmCustomerFilter(ctx, reader, filters, 1, 100)
	if errors.Is(err, ErrCRMCustomerFilter) || errors.Is(err, ErrCRMClassification) {
		return query, format, ErrCustomerExportInvalid
	}
	if err != nil {
		return query, format, err
	}
	query.SourceAccountID = filters["source_account_id"]
	query.Keyword, query.Tag = filter.Keyword, filter.Tag
	query.BusinessType, query.RequirementCategory = filter.BusinessType, filter.RequirementCategory
	query.OwnerUserID, query.CompanyID, query.Industries = filter.OwnerUserID, filter.CompanyID, filter.Industries
	return query, format, nil
}
