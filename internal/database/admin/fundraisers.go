package admin

import (
	"context"
	"errors"
	"strings"
	"time"

	"school-money-posix/backend/internal/database/fundraiser"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *adminRepository) ListFundraisers(ctx context.Context, params ListFundraisersParams) (*FundraiserList, error) {
	query := r.db.WithContext(ctx).Model(&fundraisermodel.Fundraiser{}).Joins("JOIN classes ON classes.id = fundraisers.class_id")
	if search := strings.TrimSpace(params.Search); search != "" {
		pattern := "%" + likeEscaper.Replace(search) + "%"
		query = query.Where("fundraisers.goal ILIKE ? OR classes.name ILIKE ?", pattern, pattern)
	}
	switch params.Status {
	case fundraisermodel.StatusOpen:
		query = query.Where("fundraisers.closed_at IS NULL AND NOT " + fundraiser.Blocked)
	case fundraisermodel.StatusClosed:
		query = query.Where("fundraisers.closed_at IS NOT NULL")
	case fundraisermodel.StatusBlocked:
		query = query.Where(fundraiser.Blocked)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, err
	}

	var fundraisers []fundraisermodel.Fundraiser
	err := query.
		Select(fundraiser.WithTotals).
		Preload("Class.Treasurer").
		Order("fundraisers.id DESC").
		Limit(params.Limit).
		Offset(params.Offset).
		Find(&fundraisers).Error
	if err != nil {
		return nil, err
	}

	items := make([]FundraiserListItem, len(fundraisers))
	ids := make([]int64, len(fundraisers))
	position := make(map[int64]int, len(fundraisers))
	for i, f := range fundraisers {
		items[i] = FundraiserListItem{Fundraiser: f}
		ids[i] = f.ID
		position[f.ID] = i
	}
	if len(ids) == 0 {
		return &FundraiserList{Items: items, Total: total}, nil
	}

	blocks, err := gorm.G[fundraisermodel.Block](r.db).Where("fundraiser_id IN ? AND unblocked_at IS NULL", ids).Find(ctx)
	if err != nil {
		return nil, err
	}
	for _, b := range blocks {
		items[position[b.FundraiserID]].Block = &b
	}
	return &FundraiserList{Items: items, Total: total}, nil
}

func (r *adminRepository) BlockFundraiser(ctx context.Context, fundraiserID, adminID int64, reason string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		target, err := gorm.G[fundraisermodel.Fundraiser](tx, clause.Locking{Strength: clause.LockingStrengthUpdate}).
			Where("id = ?", fundraiserID).
			First(ctx)
		if err != nil {
			return err
		}
		if target.ClosedAt != nil {
			return fundraiser.ErrClosed
		}
		block := fundraisermodel.Block{FundraiserID: fundraiserID, BlockedByID: adminID, Reason: reason, BlockedAt: time.Now()}
		err = gorm.G[fundraisermodel.Block](tx).Create(ctx, &block)
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return ErrAlreadyBlocked
		}
		return err
	})
}

func (r *adminRepository) UnblockFundraiser(ctx context.Context, fundraiserID, adminID int64, reason string) error {
	if _, err := gorm.G[fundraisermodel.Fundraiser](r.db).Where("id = ?", fundraiserID).First(ctx); err != nil {
		return err
	}
	now := time.Now()
	rows, err := gorm.G[fundraisermodel.Block](r.db).
		Where("fundraiser_id = ? AND unblocked_at IS NULL", fundraiserID).
		Updates(ctx, fundraisermodel.Block{UnblockedByID: &adminID, UnblockReason: &reason, UnblockedAt: &now})
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrNotBlocked
	}
	return nil
}
