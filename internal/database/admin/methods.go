package admin

import (
	"context"
	"errors"
	"strings"
	"time"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func (r *adminRepository) ListUsers(ctx context.Context, params ListUsersParams) (*UserList, error) {
	query := r.db.WithContext(ctx).Model(&model.User{}).Where("users.role = ?", model.RoleUser)
	if search := strings.TrimSpace(params.Search); search != "" {
		pattern := "%" + likeEscaper.Replace(search) + "%"
		query = query.Where("users.first_name || ' ' || users.last_name ILIKE ? OR users.email ILIKE ?", pattern, pattern)
	}
	switch params.Status {
	case StatusActive:
		query = query.Where("NOT EXISTS (?)", activeBlocks(r.db))
	case StatusBlocked:
		query = query.Where("EXISTS (?)", activeBlocks(r.db))
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, err
	}

	var users []model.User
	err := query.Order("users.created_at DESC, users.id DESC").Limit(params.Limit).Offset(params.Offset).Find(&users).Error
	if err != nil {
		return nil, err
	}

	items := make([]UserListItem, len(users))
	ids := make([]int64, len(users))
	position := make(map[int64]int, len(users))
	for i, u := range users {
		items[i] = UserListItem{User: u, Classes: []string{}}
		ids[i] = u.ID
		position[u.ID] = i
	}
	if len(ids) == 0 {
		return &UserList{Items: items, Total: total}, nil
	}

	if err := r.attachClasses(ctx, items, position, ids); err != nil {
		return nil, err
	}
	if err := r.attachBlocks(ctx, items, position, ids); err != nil {
		return nil, err
	}
	return &UserList{Items: items, Total: total}, nil
}

func (r *adminRepository) GetUser(ctx context.Context, id int64) (*UserDetails, error) {
	u, err := gorm.G[model.User](r.db).Where("id = ? AND role = ?", id, model.RoleUser).First(ctx)
	if err != nil {
		return nil, err
	}
	details := UserDetails{User: u, Classes: []UserClass{}, Children: []model.Child{}, Blocks: []model.UserBlock{}}

	err = r.db.WithContext(ctx).Raw(`
		SELECT classes.id, classes.name, classes.school, BOOL_OR(member.is_treasurer) AS is_treasurer
		FROM (
			SELECT id AS class_id, TRUE AS is_treasurer FROM classes WHERE treasurer_id = ?
			UNION ALL
			SELECT class_memberships.class_id, FALSE
			FROM child_parents
			JOIN class_memberships ON class_memberships.child_id = child_parents.child_id AND class_memberships.joined_at IS NOT NULL
			WHERE child_parents.user_id = ?
		) member
		JOIN classes ON classes.id = member.class_id
		GROUP BY classes.id
		ORDER BY classes.name, classes.id`, id, id).Scan(&details.Classes).Error
	if err != nil {
		return nil, err
	}
	for _, c := range details.Classes {
		details.IsTreasurer = details.IsTreasurer || c.IsTreasurer
	}

	err = r.db.WithContext(ctx).
		Joins("JOIN child_parents ON child_parents.child_id = children.id AND child_parents.user_id = ?", id).
		Preload("Membership.Class").
		Order("children.first_name, children.last_name, children.id").
		Find(&details.Children).Error
	if err != nil {
		return nil, err
	}

	err = r.db.WithContext(ctx).
		Preload("BlockedBy").Preload("UnblockedBy").
		Where("user_id = ?", id).
		Order("blocked_at DESC, id DESC").
		Find(&details.Blocks).Error
	if err != nil {
		return nil, err
	}
	return &details, nil
}

func activeBlocks(db *gorm.DB) *gorm.DB {
	return db.Table("user_blocks").Select("1").Where("user_blocks.user_id = users.id AND user_blocks.unblocked_at IS NULL")
}

// attachClasses adds the classes the users treasure and the classes their children are active in.
func (r *adminRepository) attachClasses(ctx context.Context, items []UserListItem, position map[int64]int, ids []int64) error {
	var rows []struct {
		UserID      int64
		Name        string
		IsTreasurer bool
	}
	err := r.db.WithContext(ctx).Raw(`
		SELECT classes.treasurer_id AS user_id, classes.name, TRUE AS is_treasurer
		FROM classes
		WHERE classes.treasurer_id IN ?
		UNION
		SELECT child_parents.user_id, classes.name, FALSE AS is_treasurer
		FROM child_parents
		JOIN class_memberships ON class_memberships.child_id = child_parents.child_id AND class_memberships.joined_at IS NOT NULL
		JOIN classes ON classes.id = class_memberships.class_id
		WHERE child_parents.user_id IN ?
		ORDER BY name`, ids, ids).Scan(&rows).Error
	if err != nil {
		return err
	}
	for _, row := range rows {
		item := &items[position[row.UserID]]
		item.IsTreasurer = item.IsTreasurer || row.IsTreasurer
		if len(item.Classes) == 0 || item.Classes[len(item.Classes)-1] != row.Name {
			item.Classes = append(item.Classes, row.Name)
		}
	}
	return nil
}

func (r *adminRepository) attachBlocks(ctx context.Context, items []UserListItem, position map[int64]int, ids []int64) error {
	blocks, err := gorm.G[model.UserBlock](r.db).Where("user_id IN ? AND unblocked_at IS NULL", ids).Find(ctx)
	if err != nil {
		return err
	}
	for _, b := range blocks {
		items[position[b.UserID]].Block = &b
	}
	return nil
}

func (r *adminRepository) IsBlocked(ctx context.Context, userID int64) (bool, error) {
	count, err := gorm.G[model.UserBlock](r.db).Where("user_id = ? AND unblocked_at IS NULL", userID).Count(ctx, "*")
	return count > 0, err
}

func (r *adminRepository) BlockUser(ctx context.Context, userID, adminID int64, reason string) (*model.UserBlock, error) {
	block := model.UserBlock{UserID: userID, BlockedByID: adminID, Reason: reason, BlockedAt: time.Now()}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		target, err := gorm.G[model.User](tx, clause.Locking{Strength: clause.LockingStrengthUpdate}).Where("id = ?", userID).First(ctx)
		if err != nil {
			return err
		}
		if target.Role == model.RoleAdmin {
			return ErrUserIsAdmin
		}
		blocked, err := gorm.G[model.UserBlock](tx).Where("user_id = ? AND unblocked_at IS NULL", userID).Count(ctx, "*")
		if err != nil {
			return err
		}
		if blocked > 0 {
			return ErrAlreadyBlocked
		}
		return gorm.G[model.UserBlock](tx).Create(ctx, &block)
	})
	if err != nil {
		return nil, err
	}
	return &block, nil
}

func (r *adminRepository) UnblockUser(ctx context.Context, userID, adminID int64, reason string) (*model.UserBlock, error) {
	var block model.UserBlock
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := gorm.G[model.User](tx, clause.Locking{Strength: clause.LockingStrengthUpdate}).Where("id = ?", userID).First(ctx); err != nil {
			return err
		}
		active, err := gorm.G[model.UserBlock](tx).Where("user_id = ? AND unblocked_at IS NULL", userID).First(ctx)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotBlocked
		}
		if err != nil {
			return err
		}
		now := time.Now()
		active.UnblockedByID, active.UnblockReason, active.UnblockedAt = &adminID, &reason, &now
		if err := tx.Select("UnblockedByID", "UnblockReason", "UnblockedAt").Updates(&active).Error; err != nil {
			return err
		}
		block = active
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &block, nil
}
