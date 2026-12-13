package child

import (
	"context"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

const parentLinkTable = "child_parents"

func (r *childRepository) Create(ctx context.Context, parentID int64, c model.Child) (*model.Child, error) {
	c.Parents = nil
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit("Parents").Create(&c).Error; err != nil {
			return err
		}
		link := map[string]any{"child_id": c.ID, "user_id": parentID}
		if err := tx.Table(parentLinkTable).Create(link).Error; err != nil {
			return err
		}
		return tx.Model(&c).Association("Parents").Find(&c.Parents)
	})
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *childRepository) ListByParent(ctx context.Context, parentID int64) ([]model.Child, error) {
	var list []model.Child
	err := r.db.WithContext(ctx).
		Joins("JOIN child_parents ON child_parents.child_id = children.id").
		Where("child_parents.user_id = ?", parentID).
		Order("children.id").
		Find(&list).Error
	return list, err
}

func (r *childRepository) GetForParent(ctx context.Context, id, parentID int64) (*model.Child, error) {
	var c model.Child
	err := r.db.WithContext(ctx).
		Joins("JOIN child_parents ON child_parents.child_id = children.id").
		Where("children.id = ? AND child_parents.user_id = ?", id, parentID).
		Preload("Parents", func(db *gorm.DB) *gorm.DB { return db.Order("users.id") }).
		First(&c).Error
	if err != nil {
		return nil, err
	}
	return &c, nil
}
