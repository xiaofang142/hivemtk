package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

const (
	crmManualTag = "manual"
	crmImportTag = "import"
)

type CRMCustomerTags struct {
	Tags        []string `json:"tags"`
	ManualTags  []string `json:"manual_tags"`
	ProfileTags []string `json:"profile_tags"`
	ImportTags  []string `json:"import_tags"`
}

type crmTagChange struct {
	source  string
	add     []customerProfileTag
	remove  []string
	replace bool
	scope   *CustomerDataScope
}

type crmTagSet struct {
	ordered []*model.CustomerTagAssignment
	byName  map[string]*model.CustomerTagAssignment
}

func (set *crmTagSet) add(tag string, source string, details model.CRMTagSource) {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return
	}
	key := strings.ToLower(tag)
	assignment := set.byName[key]
	if assignment == nil {
		assignment = &model.CustomerTagAssignment{Tag: tag, Sources: make(map[string]model.CRMTagSource)}
		set.ordered = append(set.ordered, assignment)
		set.byName[key] = assignment
	}
	previous := assignment.Sources[source]
	if details.Category == "" {
		details.Category = previous.Category
	}
	details.Confidence = math.Max(details.Confidence, previous.Confidence)
	assignment.Sources[source] = details
}

func collectCRMTags(customer *model.Customer, assignments []*model.CustomerTagAssignment, manual []string) crmTagSet {
	set := crmTagSet{byName: make(map[string]*model.CustomerTagAssignment)}
	for _, assignment := range assignments {
		if assignment == nil || strings.TrimSpace(assignment.Tag) == "" {
			continue
		}
		assignment.Tag = strings.TrimSpace(assignment.Tag)
		key := strings.ToLower(assignment.Tag)
		if existing := set.byName[key]; existing != nil {
			repository.MergeCRMTagAssignment(existing, assignment)
			continue
		}
		assignment.Sources = repository.CRMTagSources(assignment)
		if len(assignment.Sources) == 0 {
			assignment.Sources["legacy"] = model.CRMTagSource{Category: assignment.Category, Confidence: assignment.Confidence}
		}
		set.ordered = append(set.ordered, assignment)
		set.byName[key] = assignment
	}
	for _, tag := range manual {
		set.add(tag, crmManualTag, model.CRMTagSource{Confidence: 1})
	}
	if customer != nil {
		for _, tag := range model.ParseCRMTags(customer.Tags) {
			if set.byName[strings.ToLower(tag)] == nil && tag != "inbound" {
				set.add(tag, crmManualTag, model.CRMTagSource{Confidence: 1})
			}
		}
	}
	return set
}

func (set *crmTagSet) view() CRMCustomerTags {
	result := CRMCustomerTags{Tags: []string{}, ManualTags: []string{}, ProfileTags: []string{}, ImportTags: []string{}}
	for _, item := range set.ordered {
		if len(item.Sources) == 0 || item.Tag == "inbound" {
			continue
		}
		result.Tags = append(result.Tags, item.Tag)
		if _, manual := item.Sources[crmManualTag]; manual {
			result.ManualTags = append(result.ManualTags, item.Tag)
		}
		if _, imported := item.Sources[crmImportTag]; imported {
			result.ImportTags = append(result.ImportTags, item.Tag)
		}
		if _, profile := item.Sources[customerProfileSource]; profile {
			result.ProfileTags = append(result.ProfileTags, item.Tag)
		}
	}
	return result
}

func crmProfileAssignments(assignments []*model.CustomerTagAssignment) []*model.CustomerTagAssignment {
	set := collectCRMTags(nil, assignments, nil)
	profiles := make([]*model.CustomerTagAssignment, 0, len(set.ordered))
	for _, assignment := range set.ordered {
		if assignment.Tag == "inbound" {
			continue
		}
		profile := *assignment
		profile.Confidence = -1
		for source, details := range assignment.Sources {
			if source != crmManualTag && source != crmImportTag {
				profile.Confidence = math.Max(profile.Confidence, details.Confidence)
			}
		}
		if profile.Confidence >= 0 {
			profiles = append(profiles, &profile)
		}
	}
	return profiles
}

func (change crmTagChange) apply(set *crmTagSet) {
	remove := make(map[string]bool, len(change.remove))
	for _, name := range change.remove {
		remove[strings.ToLower(strings.TrimSpace(name))] = true
	}
	for key, assignment := range set.byName {
		if change.replace || remove[key] {
			delete(assignment.Sources, change.source)
		}
	}
	for _, tag := range change.add {
		set.add(tag.Tag, change.source, model.CRMTagSource{Category: tag.Category, Confidence: tag.Confidence})
	}
}

func (change crmTagChange) save(ctx context.Context, customer *model.Customer) (result CRMCustomerTags, err error) {
	if ctx == nil || tenant.IsSystemScope(ctx) || tenant.WriteTenantID(ctx) == 0 {
		return result, errCustomer360TenantRequired
	}
	if customer == nil || customer.ID == "" || (customer.TenantID != 0 && customer.TenantID != tenant.WriteTenantID(ctx)) || customer.CRMProjected {
		return result, ErrCRMCustomerForbidden
	}
	var scope CustomerDataScope
	if change.scope != nil {
		scope = *change.scope
	}
	defer func() {
		RecordCRMAction(ctx, scope, "customer_tags", "customer", customer.ID, err == nil,
			fmt.Sprintf("source=%s replace=%t add=%d remove=%d", change.source, change.replace, len(change.add), len(change.remove)))
	}()
	var serialized string
	err = repository.EditCRMCustomerTags(ctx, customer.ID, func(stored *model.Customer, assignments []*model.CustomerTagAssignment, manual []string) ([]*model.CustomerTagAssignment, []string, error) {
		if change.scope != nil && (!scope.AllAccounts && stored.CRMOrigins != "" && stored.CRMOrigins != "[]" || !(&CustomerPermissionService{}).AllowsWrite(scope, stored.SourceAccountID, stored.Industry, custOwnerID(0, stored))) {
			return nil, nil, ErrCRMCustomerForbidden
		}
		set := collectCRMTags(stored, assignments, manual)
		change.apply(&set)
		result = set.view()
		if change.source == crmManualTag && len(result.ManualTags) > MaxUserTags {
			return nil, nil, ErrUserTagInvalid
		}
		active := make([]*model.CustomerTagAssignment, 0, len(set.ordered))
		for _, assignment := range set.ordered {
			if len(assignment.Sources) > 0 {
				active = append(active, assignment)
			}
		}
		names := result.Tags
		if containsCRMString(model.ParseCRMTags(stored.Tags), "inbound") {
			names = append(names, "inbound")
		}
		serialized, err = SerializeTags(names)
		return active, names, err
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return CRMCustomerTags{}, ErrCustomerNotFound
	}
	if err != nil {
		return CRMCustomerTags{}, err
	}
	customer.Tags = serialized
	return result, nil
}

func manualCRMTagChange(names []string, replace bool) (crmTagChange, error) {
	change := crmTagChange{source: crmManualTag, replace: replace}
	names, err := NormalizeUserTags(model.UniqueCRMTags(names))
	if err != nil {
		return change, err
	}
	for _, name := range names {
		if name == "inbound" {
			return change, ErrUserTagInvalid
		}
		change.add = append(change.add, customerProfileTag{Tag: name, Confidence: 1})
	}
	return change, nil
}

func SyncCRMManualTags(ctx context.Context, customer *model.Customer, raw string) error {
	return syncCRMManualTags(ctx, nil, customer, raw)
}

func SyncCRMManualTagsScoped(ctx context.Context, scope CustomerDataScope, customer *model.Customer, raw string) error {
	if scope.UserID == 0 {
		return ErrCRMCustomerForbidden
	}
	return syncCRMManualTags(ctx, &scope, customer, raw)
}

func syncCRMManualTags(ctx context.Context, scope *CustomerDataScope, customer *model.Customer, raw string) error {
	change, err := manualCRMTagChange(model.ParseCRMTags(raw), true)
	if err != nil {
		return err
	}
	change.scope = scope
	_, err = change.save(ctx, customer)
	return err
}

func (s *Customer360Service) ChangeCustomerTags(ctx context.Context, scope CustomerDataScope, key, action, source string, names []string) (CRMCustomerTags, error) {
	if scope.UserID == 0 {
		return CRMCustomerTags{}, ErrCRMCustomerForbidden
	}
	change, err := manualCRMTagChange(names, action == "replace")
	if action == "remove" {
		if source == "profile" {
			source = customerProfileSource
		}
		if source == "" {
			source = crmManualTag
		}
		if source != customerProfileSource && source != crmManualTag && source != crmImportTag {
			return CRMCustomerTags{}, ErrUserTagInvalid
		}
		change = crmTagChange{source: source, remove: model.UniqueCRMTags(names)}
		if len(change.remove) != 1 || utf8.RuneCountInString(change.remove[0]) > 100 {
			return CRMCustomerTags{}, ErrUserTagInvalid
		}
	} else if err != nil || (action != "add" && action != "replace") || (action == "add" && len(change.add) != 1) || (source != "" && source != crmManualTag) {
		return CRMCustomerTags{}, ErrUserTagInvalid
	}
	change.scope = &scope
	return s.applyCRMTagChange(ctx, key, change)
}

func (s *Customer360Service) tagCustomer(ctx context.Context, key string) (*model.Customer, error) {
	if ctx == nil || tenant.IsSystemScope(ctx) || tenant.WriteTenantID(ctx) == 0 {
		return nil, errCustomer360TenantRequired
	}
	if key == "" || s.customerRepo == nil {
		return nil, nil
	}
	customer, err := s.customerRecordByKey(ctx, key)
	if customer == nil && err == nil {
		customer, err = s.customerRepo.GetByUnifiedID(ctx, key)
	}
	if customer == nil && err == nil && s.sessionRepo != nil {
		sessions, readErr := s.sessionRepo.GetByUserID(ctx, key)
		if readErr != nil {
			return nil, readErr
		}
		customer = s.resolveCustomerForSessions(ctx, sessions)
	}
	if err != nil {
		return nil, err
	}
	if customer != nil && (customer.TenantID != tenant.WriteTenantID(ctx) || customer.MergedIntoID != "") {
		return nil, ErrCRMCustomerForbidden
	}
	return customer, nil
}

func (s *Customer360Service) CustomerTagsScoped(ctx context.Context, scope CustomerDataScope, key string) (CRMCustomerTags, error) {
	if scope.UserID == 0 {
		return CRMCustomerTags{}, ErrCRMCustomerForbidden
	}
	return s.customerTagsByScope(ctx, &scope, key)
}

func (s *Customer360Service) customerTagsByScope(ctx context.Context, scope *CustomerDataScope, key string) (CRMCustomerTags, error) {
	key = strings.TrimSpace(key)
	customer, err := s.tagCustomer(ctx, key)
	if err != nil {
		return CRMCustomerTags{}, err
	}
	if scope != nil && customer == nil && !scope.AllAccounts {
		return CRMCustomerTags{}, ErrCRMCustomerForbidden
	}
	if scope != nil && customer != nil {
		customer, err = (&CustomerPermissionService{}).visibleCustomerOrigin(ctx, *scope, customer)
		if err != nil {
			return CRMCustomerTags{}, err
		}
		if customer.CRMProjected {
			visible := CRMCustomerTags{Tags: []string{}, ManualTags: []string{}, ProfileTags: []string{}, ImportTags: []string{}}
			for _, tag := range model.ParseCRMTags(customer.Tags) {
				if tag != "inbound" {
					visible.Tags = append(visible.Tags, tag)
				}
			}
			return visible, nil
		}
	}
	var assignments []*model.CustomerTagAssignment
	if customer != nil {
		key = customer.ID
		if s.tagRepo != nil {
			assignments, err = s.tagRepo.ListByCustomerID(ctx, key)
			if err != nil {
				return CRMCustomerTags{}, err
			}
		}
	}
	var manual []string
	if s.userTagRepo != nil && key != "" {
		manual, err = s.userTagRepo.GetTagsByUser(ctx, key)
		if err != nil {
			return CRMCustomerTags{}, err
		}
	}
	set := collectCRMTags(customer, assignments, manual)
	return set.view(), nil
}

func (s *Customer360Service) applyCRMTagChange(ctx context.Context, key string, change crmTagChange) (CRMCustomerTags, error) {
	key = strings.TrimSpace(key)
	customer, err := s.tagCustomer(ctx, key)
	if err != nil {
		return CRMCustomerTags{}, err
	}
	if customer != nil {
		return change.save(ctx, customer)
	}
	if key == "" || change.source != crmManualTag || s.userTagRepo == nil || (change.scope != nil && !change.scope.AllAccounts) {
		return CRMCustomerTags{}, ErrCRMCustomerForbidden
	}
	var result CRMCustomerTags
	err = repository.NewCustomerRepository().WithTransaction(ctx, func(tx context.Context) error {
		current, err := s.userTagRepo.GetTagsByUser(tx, key)
		if err != nil {
			return err
		}
		set := collectCRMTags(nil, nil, current)
		change.apply(&set)
		result = set.view()
		if len(result.ManualTags) > MaxUserTags {
			return ErrUserTagInvalid
		}
		var removed []string
		for _, name := range current {
			if !containsCRMString(result.ManualTags, name) {
				removed = append(removed, name)
			}
		}
		if err := s.userTagRepo.RemoveTags(tx, key, removed); err != nil {
			return err
		}
		return s.userTagRepo.AddTags(tx, key, result.ManualTags)
	})
	if change.scope != nil {
		RecordCRMAction(ctx, *change.scope, "customer_tags", "customer", key, err == nil, "source=manual legacy=true")
	}
	if err != nil {
		return CRMCustomerTags{}, err
	}
	return result, nil
}

func (s *UserTagService) customerTags() *Customer360Service {
	return &Customer360Service{customerRepo: repository.NewCustomerRepository(), tagRepo: repository.NewCustomerTagAssignmentRepository(), userTagRepo: s.tagRepo}
}
