package fundraiser

import (
	"context"
	"database/sql"

	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	withTotals = `fundraisers.*,
		(SELECT count(*) FROM class_memberships WHERE class_id = fundraisers.class_id AND joined_at IS NOT NULL) AS children_count,
		(SELECT coalesce(sum(amount), 0) FROM fundraiser_payments WHERE fundraiser_id = fundraisers.id) AS collected_amount`

	visibleTo = `fundraisers.class_id IN (SELECT id FROM classes WHERE treasurer_id = @user OR id IN (
		SELECT class_id FROM class_memberships WHERE joined_at IS NOT NULL AND child_id IN (SELECT child_id FROM child_parents WHERE user_id = @user)))`

	activeChildOf = `id IN (SELECT child_id FROM class_memberships WHERE joined_at IS NOT NULL AND class_id = (SELECT class_id FROM fundraisers WHERE id = ?))`
)

func (r *fundraiserRepository) Create(ctx context.Context, f model.Fundraiser) (*model.Fundraiser, error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		account, err := ledger.New(tx).CreateAccount(ctx)
		if err != nil {
			return err
		}
		f.AccountID = account.ID
		return gorm.G[model.Fundraiser](tx).Create(ctx, &f)
	})
	if err != nil {
		return nil, err
	}
	return r.get(ctx, f.ID)
}

func (r *fundraiserRepository) ListForUser(ctx context.Context, userID int64) ([]model.Fundraiser, error) {
	return r.withTotals().
		Where(visibleTo, sql.Named("user", userID)).
		Order("id DESC").
		Find(ctx)
}

func (r *fundraiserRepository) GetForUser(ctx context.Context, id, userID int64) (*model.Fundraiser, error) {
	f, err := r.withTotals().
		Where("id = ?", id).
		Where(visibleTo, sql.Named("user", userID)).
		First(ctx)
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func (r *fundraiserRepository) get(ctx context.Context, id int64) (*model.Fundraiser, error) {
	f, err := r.withTotals().
		Where("id = ?", id).
		First(ctx)
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func (r *fundraiserRepository) withTotals() gorm.ChainInterface[model.Fundraiser] {
	return gorm.G[model.Fundraiser](r.db).
		Select(withTotals).
		Preload("Class", nil).
		Preload("Account", nil)
}

func (r *fundraiserRepository) Update(ctx context.Context, id int64, details model.Fundraiser) (*model.Fundraiser, error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		f, err := gorm.G[model.Fundraiser](
			tx,
			clause.Locking{Strength: clause.LockingStrengthUpdate},
		).
			Where("id = ?", id).
			First(ctx)
		if err != nil {
			return err
		}
		if details.AmountPerChild != f.AmountPerChild {
			payments, err := gorm.G[model.FundraiserPayment](tx).
				Where("fundraiser_id = ?", id).
				Count(ctx, "*")
			if err != nil {
				return err
			}
			if payments > 0 {
				return ErrAmountPerChildLocked
			}
		}
		return tx.
			Model(&model.Fundraiser{ID: id}).
			Updates(map[string]any{
				"goal":             details.Goal,
				"description":      details.Description,
				"start_date":       details.StartDate,
				"end_date":         details.EndDate,
				"amount_per_child": details.AmountPerChild,
			}).
			Error
	})
	if err != nil {
		return nil, err
	}
	return r.get(ctx, id)
}

func (r *fundraiserRepository) ListChildren(ctx context.Context, id int64) ([]Child, error) {
	children, err := gorm.G[model.Child](r.db).
		Where(activeChildOf, id).
		Order("last_name, first_name, id").
		Find(ctx)
	if err != nil {
		return nil, err
	}

	var paid []struct {
		ChildID int64
		Amount  int64
	}
	err = r.db.WithContext(ctx).
		Model(&model.FundraiserPayment{}).
		Select("child_id, sum(amount) AS amount").
		Where("fundraiser_id = ?", id).
		Group("child_id").
		Scan(&paid).
		Error
	if err != nil {
		return nil, err
	}
	paidByChild := make(map[int64]int64, len(paid))
	for _, p := range paid {
		paidByChild[p.ChildID] = p.Amount
	}

	list := make([]Child, 0, len(children))
	for _, c := range children {
		list = append(list, Child{Child: c, PaidAmount: paidByChild[c.ID]})
	}
	return list, nil
}

func (r *fundraiserRepository) SetLogoID(ctx context.Context, id int64, logoID *string) (*string, error) {
	var old model.Fundraiser
	err := gorm.G[model.Fundraiser](r.db).
		Raw("UPDATE fundraisers SET logo_id = ? WHERE id = ? RETURNING old.id, old.logo_id", logoID, id).
		Scan(ctx, &old)
	if err != nil {
		return nil, err
	}
	if old.ID == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return old.LogoID, nil
}
