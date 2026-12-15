package repository

import (
	"context"
	"encoding/json"
	"math"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenancyidx"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func CRMTagSources(assignment *model.CustomerTagAssignment) map[string]model.CRMTagSource {
	sources := make(map[string]model.CRMTagSource, len(assignment.Sources)+1)
	for source, details := range assignment.Sources {
		sources[source] = details
	}
	if len(sources) == 0 && assignment.Source != "" {
		sources[assignment.Source] = model.CRMTagSource{Category: assignment.Category, Confidence: assignment.Confidence}
	}
	if details, ok := sources["user"]; ok {
		sources["manual"] = details
		delete(sources, "user")
	}
	if details, ok := sources["profile"]; ok {
		if canonical, exists := sources["ai_profile"]; !exists || canonical.Confidence < details.Confidence {
			sources["ai_profile"] = details
		}
		delete(sources, "profile")
	}
	return sources
}

func MergeCRMTagAssignment(current, incoming *model.CustomerTagAssignment) {
	current.Sources = CRMTagSources(current)
	if len(current.Sources) == 0 && current.ID != "" {
		current.Sources["legacy"] = model.CRMTagSource{Category: current.Category, Confidence: current.Confidence}
	}
	changes := CRMTagSources(incoming)
	if len(changes) == 0 {
		changes[current.Source] = model.CRMTagSource{Category: incoming.Category, Confidence: incoming.Confidence}
	}
	for source, details := range changes {
		previous := current.Sources[source]
		if details.Category == "" {
			details.Category = previous.Category
		}
		details.Confidence = math.Max(previous.Confidence, details.Confidence)
		current.Sources[source] = details
	}
	selectCRMTagSource(current)
}

func selectCRMTagSource(assignment *model.CustomerTagAssignment) {
	first := true
	for source, details := range assignment.Sources {
		if first || details.Confidence > assignment.Confidence || (details.Confidence == assignment.Confidence && source < assignment.Source) {
			assignment.Source, assignment.Category, assignment.Confidence = source, details.Category, details.Confidence
			first = false
		}
	}
}

func saveCRMTagAssignment(tx *gorm.DB, assignment *model.CustomerTagAssignment) error {
	return tx.Model(assignment).Where("tenant_id = ? AND customer_id = ?", assignment.TenantID, assignment.CustomerID).
		Select("sources", "category", "source", "confidence").Updates(assignment).Error
}

func lockCRMTagCustomer(tx *gorm.DB, tenantID uint, id string) (*model.Customer, error) {
	var customer model.Customer
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND id = ? AND coalesce(merged_into_id, '') = ''", tenantID, id).First(&customer).Error
	return &customer, err
}

func upsertImportedCRMTag(ctx context.Context, tx *gorm.DB, assignment *model.CustomerTagAssignment) error {
	customer, err := lockCRMTagCustomer(tx, assignment.TenantID, assignment.CustomerID)
	if err != nil {
		return err
	}
	if err := upsertCRMTagAssignment(tx, assignment); err != nil {
		return err
	}
	names := append(model.ParseCRMTags(customer.Tags), assignment.Tag)
	var existing []string
	if err := tx.Model(&model.CustomerTagAssignment{}).Where("tenant_id = ? AND customer_id = ?", customer.TenantID, customer.ID).Order("created_at, id").Pluck("tag", &existing).Error; err != nil {
		return err
	}
	return writeCRMCustomerTags(ctx, tx, customer, append(names, existing...))
}

type CRMTagEditor func(customer *model.Customer, assignments []*model.CustomerTagAssignment, manual []string) ([]*model.CustomerTagAssignment, []string, error)

func EditCRMCustomerTags(ctx context.Context, id string, edit CRMTagEditor) error {
	database, err := (&customerTagAssignmentRepository{}).database(ctx)
	if err != nil {
		return err
	}
	return database.Transaction(func(tx *gorm.DB) error {
		tid := tenant.WriteTenantID(ctx)
		customer, err := lockCRMTagCustomer(tx, tid, id)
		if err != nil {
			return err
		}
		var assignments []*model.CustomerTagAssignment
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND customer_id = ?", tid, id).Order("created_at, id").Find(&assignments).Error; err != nil {
			return err
		}
		var manual []string
		if tenancyidx.IsTenantTable("user_tags") {
			if err := tx.Model(&model.UserTag{}).Where("tenant_id = ? AND user_id = ?", tid, id).Order("id").Pluck("tag_name", &manual).Error; err != nil {
				return err
			}
		}
		updated, names, err := edit(customer, assignments, manual)
		if err != nil {
			return err
		}
		retained := make(map[string]bool, len(updated))
		for _, assignment := range updated {
			assignment.TenantID, assignment.CustomerID = tid, id
			selectCRMTagSource(assignment)
			if assignment.ID == "" {
				if err := tx.Create(assignment).Error; err != nil {
					return err
				}
			} else if err := saveCRMTagAssignment(tx, assignment); err != nil {
				return err
			}
			retained[assignment.ID] = true
		}
		var removed []string
		for _, previous := range assignments {
			if !retained[previous.ID] {
				removed = append(removed, previous.ID)
			}
		}
		if len(removed) > 0 {
			if err := tx.Where("tenant_id = ? AND customer_id = ? AND id IN ?", tid, id, removed).Delete(&model.CustomerTagAssignment{}).Error; err != nil {
				return err
			}
		}
		if len(manual) > 0 {
			if err := tx.Where("tenant_id = ? AND user_id = ? AND tag_name IN ?", tid, id, manual).Delete(&model.UserTag{}).Error; err != nil {
				return err
			}
		}
		return writeCRMCustomerTags(ctx, tx, customer, names)
	})
}

func writeCRMCustomerTags(ctx context.Context, tx *gorm.DB, customer *model.Customer, names []string) error {
	names = model.UniqueCRMTags(names)
	if err := model.SetCustomerTags(customer, names); err != nil {
		return err
	}
	updates := map[string]any{"tags": customer.Tags}
	if customer.CRMOrigins != "" && customer.CRMOrigins != "[]" {
		origins, err := CRMCustomerOrigins(ctx, customer)
		if err != nil {
			return err
		}
		active := make(map[string]bool, len(names))
		assigned := make(map[string]bool, len(names))
		for _, name := range names {
			active[strings.ToLower(name)] = true
		}
		for i := range origins {
			retained := []string{}
			for _, name := range model.ParseCRMTags(origins[i].Tags) {
				if active[strings.ToLower(name)] {
					retained = append(retained, name)
					assigned[strings.ToLower(name)] = true
				}
			}
			if err := model.SetCustomerTags(&origins[i], retained); err != nil {
				return err
			}
		}
		primary := model.ParseCRMTags(origins[0].Tags)
		for _, name := range names {
			if !assigned[strings.ToLower(name)] {
				primary = append(primary, name)
			}
		}
		if err := model.SetCustomerTags(&origins[0], primary); err != nil {
			return err
		}
		encoded, err := json.Marshal(origins)
		if err != nil {
			return err
		}
		customer.CRMOrigins = string(encoded)
		updates["crm_origins"] = customer.CRMOrigins
	}
	return tx.Model(&model.Customer{}).Where("tenant_id = ? AND id = ?", tenant.WriteTenantID(ctx), customer.ID).Updates(updates).Error
}
