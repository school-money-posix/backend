package admin

import (
	"context"
	"errors"
	"strings"
	"time"

	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

const classWithCounts = `classes.*,
	(SELECT count(*) FROM class_memberships WHERE class_id = classes.id AND joined_at IS NOT NULL) AS children_count,
	(SELECT count(*) FROM fundraisers WHERE class_id = classes.id AND closed_at IS NULL AND NOT ` + fundraiser.Blocked + `) AS active_fundraisers_count`

func (r *adminRepository) ListClasses(ctx context.Context, params ListClassesParams) (*ClassList, error) {
	query := r.db.WithContext(ctx).Model(&model.Class{}).Joins("JOIN users ON users.id = classes.treasurer_id")
	if search := strings.TrimSpace(params.Search); search != "" {
		pattern := "%" + likeEscaper.Replace(search) + "%"
		query = query.Where(
			"classes.name ILIKE ? OR classes.school ILIKE ? OR users.first_name || ' ' || users.last_name ILIKE ? OR users.email ILIKE ?",
			pattern, pattern, pattern, pattern,
		)
	}
	switch params.Status {
	case StatusActive:
		query = query.Where("NOT " + class.Blocked)
	case StatusBlocked:
		query = query.Where(class.Blocked)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, err
	}

	var classes []model.Class
	err := query.
		Select(classWithCounts).
		Preload("Treasurer").
		Order("classes.id DESC").
		Limit(params.Limit).
		Offset(params.Offset).
		Find(&classes).Error
	if err != nil {
		return nil, err
	}

	items := make([]ClassListItem, len(classes))
	ids := make([]int64, len(classes))
	position := make(map[int64]int, len(classes))
	for i, c := range classes {
		items[i] = ClassListItem{Class: c}
		ids[i] = c.ID
		position[c.ID] = i
	}
	if len(ids) == 0 {
		return &ClassList{Items: items, Total: total}, nil
	}

	blocks, err := gorm.G[model.ClassBlock](r.db).Where("class_id IN ? AND unblocked_at IS NULL", ids).Find(ctx)
	if err != nil {
		return nil, err
	}
	for _, b := range blocks {
		items[position[b.ClassID]].Block = &b
	}
	return &ClassList{Items: items, Total: total}, nil
}

func (r *adminRepository) BlockClass(ctx context.Context, classID, adminID int64, reason string) error {
	block := model.ClassBlock{ClassID: classID, BlockedByID: adminID, Reason: reason, BlockedAt: time.Now()}
	err := gorm.G[model.ClassBlock](r.db).Create(ctx, &block)
	switch {
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return ErrAlreadyBlocked
	case errors.Is(err, gorm.ErrForeignKeyViolated):
		return gorm.ErrRecordNotFound
	}
	return err
}

func (r *adminRepository) UnblockClass(ctx context.Context, classID, adminID int64, reason string) error {
	if _, err := gorm.G[model.Class](r.db).Where("id = ?", classID).First(ctx); err != nil {
		return err
	}
	now := time.Now()
	rows, err := gorm.G[model.ClassBlock](r.db).
		Where("class_id = ? AND unblocked_at IS NULL", classID).
		Updates(ctx, model.ClassBlock{UnblockedByID: &adminID, UnblockReason: &reason, UnblockedAt: &now})
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrNotBlocked
	}
	return nil
}
