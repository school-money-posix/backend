package class

import (
	"context"
	"errors"
	"fmt"
	"time"

	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	WithChildrenCount = `classes.*,
		(SELECT count(*) FROM class_memberships WHERE class_id = classes.id AND joined_at IS NOT NULL) AS children_count,
		` + Blocked + ` AS is_blocked`

	maxAccessCodeAttempts = 5
)

var errAccessCodeCollisions = fmt.Errorf("no unique access code after %d attempts", maxAccessCodeAttempts)

func (r *classRepository) Create(ctx context.Context, treasurerID int64, c model.Class) (*model.Class, error) {
	c.TreasurerID = treasurerID
	for range maxAccessCodeAttempts {
		c.AccessCode = r.newAccessCode()
		c.AccessCodeGeneratedAt = time.Now()
		result := gorm.WithResult()
		if err := gorm.G[model.Class](r.db, clause.OnConflict{DoNothing: true}, result).Create(ctx, &c); err != nil {
			return nil, err
		}
		if result.RowsAffected == 1 {
			return r.get(ctx, c.ID)
		}
	}
	return nil, errAccessCodeCollisions
}

func (r *classRepository) get(ctx context.Context, id int64) (*model.Class, error) {
	c, err := gorm.G[model.Class](r.db).Preload("Treasurer", nil).Where("id = ?", id).First(ctx)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *classRepository) ListForUser(ctx context.Context, userID int64) ([]model.Class, error) {
	return r.withChildrenOf(userID).
		Where("treasurer_id = ? OR id IN (SELECT class_id FROM class_memberships WHERE child_id IN (?))", userID, r.childrenOf(userID)).
		Order("id").
		Find(ctx)
}

func (r *classRepository) GetForUser(ctx context.Context, id, userID int64) (*model.Class, error) {
	c, err := r.withChildrenOf(userID).
		Where("id = ? AND (treasurer_id = ? OR id IN (SELECT class_id FROM class_memberships WHERE joined_at IS NOT NULL AND child_id IN (?)))", id, userID, r.childrenOf(userID)).
		First(ctx)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *classRepository) withChildrenOf(userID int64) gorm.ChainInterface[model.Class] {
	return gorm.G[model.Class](r.db).
		Select(WithChildrenCount).
		Preload("Treasurer", nil).
		Preload("Memberships", func(db gorm.PreloadBuilder) error {
			db.Where("child_id IN (?)", r.childrenOf(userID)).Order("child_id")
			return nil
		}).
		Preload("Memberships.Child", nil)
}

func (r *classRepository) childrenOf(userID int64) *gorm.DB {
	return r.db.Table("child_parents").Select("child_id").Where("user_id = ?", userID)
}

func (r *classRepository) RegenerateAccessCode(ctx context.Context, id int64) (*model.Class, error) {
	for range maxAccessCodeAttempts {
		var updated model.Class
		err := gorm.G[model.Class](r.db).Raw(
			"UPDATE classes SET access_code = ?, access_code_generated_at = ? WHERE id = ? RETURNING *",
			r.newAccessCode(), time.Now(), id,
		).Scan(ctx, &updated)
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if updated.ID == 0 {
			return nil, gorm.ErrRecordNotFound
		}
		return &updated, nil
	}
	return nil, errAccessCodeCollisions
}

func (r *classRepository) Join(ctx context.Context, childID, requestedByID int64, accessCode string) (*model.ClassMembership, error) {
	var m model.ClassMembership
	err := gorm.G[model.ClassMembership](r.db).Raw(`
		INSERT INTO class_memberships (child_id, class_id, requested_by_id, requested_at, joined_at)
		SELECT ?, id, ?, now(), CASE WHEN requires_approval THEN NULL ELSE now() END
		FROM classes WHERE access_code = ? AND NOT `+Blocked+`
		RETURNING *`,
		childID, requestedByID, accessCode,
	).Scan(ctx, &m)
	if err != nil {
		return nil, err
	}
	if m.ClassID == 0 {
		if _, err := gorm.G[model.Class](r.db).Where("access_code = ?", accessCode).First(ctx); err != nil {
			return nil, err
		}
		return nil, ErrBlocked
	}

	c, err := r.get(ctx, m.ClassID)
	if err != nil {
		return nil, err
	}
	m.Class = *c
	return &m, nil
}

const joinRequestOf = "class_id = ? AND child_id = ? AND joined_at IS NULL"

func (r *classRepository) ListJoinRequests(ctx context.Context, classID int64) ([]model.ClassMembership, error) {
	return gorm.G[model.ClassMembership](r.db).
		Preload("Child", nil).
		Preload("RequestedBy", nil).
		Where("class_id = ? AND joined_at IS NULL", classID).
		Order("requested_at, child_id").
		Find(ctx)
}

func (r *classRepository) ApproveJoinRequest(ctx context.Context, classID, childID int64) error {
	rows, err := gorm.G[model.ClassMembership](r.db).Where(joinRequestOf, classID, childID).Update(ctx, "joined_at", time.Now())
	return oneRow(rows, err)
}

func (r *classRepository) RejectJoinRequest(ctx context.Context, classID, childID int64) error {
	rows, err := gorm.G[model.ClassMembership](r.db).Where(joinRequestOf, classID, childID).Delete(ctx)
	return oneRow(rows, err)
}

func (r *classRepository) ListChildren(ctx context.Context, classID int64) ([]model.ClassMembership, error) {
	return gorm.G[model.ClassMembership](r.db).
		Preload("Child", nil).
		Preload("Child.Parents", func(db gorm.PreloadBuilder) error {
			db.Order("users.id")
			return nil
		}).
		Where("class_id = ? AND joined_at IS NOT NULL", classID).
		Order("joined_at, child_id").
		Find(ctx)
}

func (r *classRepository) RemoveChild(ctx context.Context, classID, childID int64) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		rows, err := gorm.G[model.ClassMembership](tx).
			Where("class_id = ? AND child_id = ?", classID, childID).
			Delete(ctx)
		if err := oneRow(rows, err); err != nil {
			return err
		}
		blocked, err := gorm.G[model.Class](tx).Where("id = ?", classID).Where(Blocked).Count(ctx, "*")
		if err != nil {
			return err
		}
		if blocked > 0 {
			return ErrBlocked
		}
		return fundraiser.RefundRemovedChild(ctx, tx, classID, childID)
	})
}

func oneRow(rows int, err error) error {
	if err == nil && rows == 0 {
		return gorm.ErrRecordNotFound
	}
	return err
}
