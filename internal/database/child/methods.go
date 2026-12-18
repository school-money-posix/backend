package child

import (
	"context"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

const parentJoin = "JOIN child_parents ON child_parents.child_id = children.id"

func (r *childRepository) Create(ctx context.Context, parentID int64, c model.Child) (*model.Child, error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit("Parents").Create(&c).Error; err != nil {
			return err
		}
		if err := addParent(tx, c.ID, parentID); err != nil {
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
		Joins(parentJoin).
		Where("child_parents.user_id = ?", parentID).
		Preload("Membership.Class").
		Order("children.id").
		Find(&list).Error
	return list, err
}

func (r *childRepository) GetForParent(ctx context.Context, id, parentID int64) (*model.Child, error) {
	var c model.Child
	err := r.db.WithContext(ctx).
		Joins(parentJoin).
		Where("children.id = ? AND child_parents.user_id = ?", id, parentID).
		Preload("Parents", func(db *gorm.DB) *gorm.DB { return db.Order("users.id") }).
		Preload("Membership.Class").
		First(&c).Error
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *childRepository) SetDetails(ctx context.Context, id int64, details model.Child) error {
	res := r.db.WithContext(ctx).Model(&model.Child{ID: id}).Updates(map[string]any{
		"first_name": details.FirstName,
		"last_name":  details.LastName,
		"birth_date": details.BirthDate,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *childRepository) Delete(ctx context.Context, id int64) (*string, error) {
	var deleted model.Child
	err := gorm.G[model.Child](r.db).Raw(`
		WITH withdrawn AS (DELETE FROM class_memberships WHERE child_id = ? AND joined_at IS NULL)
		DELETE FROM children WHERE id = ? RETURNING id, avatar_id`,
		id, id,
	).Scan(ctx, &deleted)
	if err != nil {
		return nil, err
	}
	if deleted.ID == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return deleted.AvatarID, nil
}

func (r *childRepository) AddParent(ctx context.Context, childID, userID int64) error {
	return addParent(r.db.WithContext(ctx), childID, userID)
}

func addParent(db *gorm.DB, childID, userID int64) error {
	return db.Table("child_parents").Create(map[string]any{"child_id": childID, "user_id": userID}).Error
}

func (r *childRepository) SetAvatarID(ctx context.Context, id int64, avatarID *string) (*string, error) {
	var old model.Child
	err := r.db.WithContext(ctx).Raw("UPDATE children SET avatar_id = ? WHERE id = ? RETURNING old.id, old.avatar_id", avatarID, id).Scan(&old).Error
	if err != nil {
		return nil, err
	}
	if old.ID == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return old.AvatarID, nil
}
