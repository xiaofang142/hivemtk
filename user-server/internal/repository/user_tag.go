package repository

import (
	"context"
	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
)

type UserTagRepository interface {
	AddTag(ctx context.Context, userID, tagName string) error
	AddTags(ctx context.Context, userID string, tagNames []string) error
	RemoveTag(ctx context.Context, userID, tagName string) error
	RemoveTags(ctx context.Context, userID string, tagNames []string) error
	GetTagsByUser(ctx context.Context, userID string) ([]string, error)
	GetUsersByTag(ctx context.Context, tagName string) ([]string, error)
	DeleteTagsByUser(ctx context.Context, userID string) error
	DeleteTagsByName(ctx context.Context, tagName string) error
	HasTag(ctx context.Context, userID, tagName string) (bool, error)
}

type userTagRepo struct {
	db *gorm.DB
}

func NewUserTagRepository() UserTagRepository {
	return &userTagRepo{db: _db.GetDB()}
}

func NewUserTagRepositoryWithDB(db *gorm.DB) UserTagRepository {
	return &userTagRepo{db: db}
}

func (r *userTagRepo) database(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(txContextKey{}).(*gorm.DB); ok && tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *userTagRepo) AddTag(ctx context.Context, userID, tagName string) error {
	exists, err := r.HasTag(ctx, userID, tagName)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}

	tag := &model.UserTag{
		UserID:  userID,
		TagName: tagName,
	}
	return r.database(ctx).Create(tag).Error
}

func (r *userTagRepo) AddTags(ctx context.Context, userID string, tagNames []string) error {
	if len(tagNames) == 0 {
		return nil
	}

	existingTags, err := r.GetTagsByUser(ctx, userID)
	if err != nil {
		return err
	}

	existingTagSet := make(map[string]bool)
	for _, tag := range existingTags {
		existingTagSet[tag] = true
	}

	var newTags []model.UserTag
	for _, tagName := range tagNames {
		if !existingTagSet[tagName] {
			newTags = append(newTags, model.UserTag{
				UserID:  userID,
				TagName: tagName,
			})
		}
	}

	if len(newTags) == 0 {
		return nil
	}

	return r.database(ctx).Create(&newTags).Error
}

func (r *userTagRepo) RemoveTag(ctx context.Context, userID, tagName string) error {
	return r.database(ctx).Where("user_id = ? AND tag_name = ?", userID, tagName).
		Delete(&model.UserTag{}).Error
}

func (r *userTagRepo) RemoveTags(ctx context.Context, userID string, tagNames []string) error {
	if len(tagNames) == 0 {
		return nil
	}

	return r.database(ctx).Where("user_id = ? AND tag_name IN ?", userID, tagNames).
		Delete(&model.UserTag{}).Error
}

func (r *userTagRepo) GetTagsByUser(ctx context.Context, userID string) ([]string, error) {
	var tags []model.UserTag
	err := r.database(ctx).Where("user_id = ?", userID).
		Find(&tags).Error
	if err != nil {
		return nil, err
	}

	tagNames := make([]string, len(tags))
	for i, tag := range tags {
		tagNames[i] = tag.TagName
	}
	return tagNames, nil
}

func (r *userTagRepo) GetUsersByTag(ctx context.Context, tagName string) ([]string, error) {
	var tags []model.UserTag
	err := r.database(ctx).Where("tag_name = ?", tagName).
		Find(&tags).Error
	if err != nil {
		return nil, err
	}

	userIDs := make([]string, len(tags))
	for i, tag := range tags {
		userIDs[i] = tag.UserID
	}
	return userIDs, nil
}

func (r *userTagRepo) DeleteTagsByUser(ctx context.Context, userID string) error {
	return r.database(ctx).Where("user_id = ?", userID).
		Delete(&model.UserTag{}).Error
}

func (r *userTagRepo) DeleteTagsByName(ctx context.Context, tagName string) error {
	return r.database(ctx).Where("tag_name = ?", tagName).
		Delete(&model.UserTag{}).Error
}

func (r *userTagRepo) HasTag(ctx context.Context, userID, tagName string) (bool, error) {
	var count int64
	err := r.database(ctx).Model(&model.UserTag{}).
		Where("user_id = ? AND tag_name = ?", userID, tagName).
		Count(&count).Error
	return count > 0, err
}
