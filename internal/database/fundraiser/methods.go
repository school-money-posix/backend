package fundraiser

import (
	"context"
	"database/sql"
	"errors"

	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/util"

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
		f, err := lockFundraiser(ctx, tx, id)
		if err != nil {
			return err
		}
		err = tx.
			Model(&model.Fundraiser{ID: id}).
			Updates(map[string]any{
				"goal":             details.Goal,
				"description":      details.Description,
				"start_date":       details.StartDate,
				"end_date":         details.EndDate,
				"amount_per_child": details.AmountPerChild,
			}).
			Error
		if err != nil {
			return err
		}
		f.Goal, f.AmountPerChild = details.Goal, details.AmountPerChild
		return refundOverpaid(ctx, tx, f)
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

func (r *fundraiserRepository) Pay(ctx context.Context, params PayParams) (*PayResult, error) {
	var payment PayResult
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		f, err := lockFundraiser(ctx, tx, params.FundraiserID)
		if err != nil {
			return err
		}

		child, err := gorm.G[model.Child](tx).
			Where(activeChildOf, f.ID).
			Where("id = ?", params.ChildID).
			First(ctx)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrChildNotInClass
		}
		if err != nil {
			return err
		}

		paid, err := paidFor(tx, f.ID, child.ID)
		if err != nil {
			return err
		}
		remaining := f.AmountPerChild - paid
		if remaining <= 0 {
			return ErrAlreadyPaid
		}

		payer, err := gorm.G[model.User](tx).
			Where("id = ?", params.PaidByID).
			First(ctx)
		if err != nil {
			return err
		}
		if payer.WalletAccountID == nil {
			return ledger.ErrInsufficientFunds
		}

		l := ledger.New(tx)
		childName := child.FirstName + " " + child.LastName
		transfer, err := l.Transfer(ctx, ledger.TransferParams{
			FromAccountID: *payer.WalletAccountID,
			ToAccountID:   f.AccountID,
			Amount:        params.Amount,
			Kind:          model.TransferKindTransfer,
			Title:         f.Goal,
			Details:       "Payment for " + childName,
		})
		if err != nil {
			return err
		}

		counted := min(params.Amount, remaining)
		if change := params.Amount - counted; change > 0 {
			_, err := l.Transfer(ctx, ledger.TransferParams{
				FromAccountID: f.AccountID,
				ToAccountID:   *payer.WalletAccountID,
				Amount:        change,
				Kind:          model.TransferKindTransfer,
				Title:         f.Goal,
				Details:       "Change for " + childName,
			})
			if err != nil {
				return err
			}
		}

		payment.FundraiserPayment = model.FundraiserPayment{
			FundraiserID: f.ID,
			ChildID:      child.ID,
			TransferID:   transfer.ID,
			Amount:       counted,
		}
		if err := gorm.G[model.FundraiserPayment](tx).Create(ctx, &payment.FundraiserPayment); err != nil {
			return err
		}
		payment.Fundraiser, payment.Child, payment.Transfer, payment.PaidBy = f, child, *transfer, payer
		payment.Change = params.Amount - counted
		payment.PaidAmount = paid + counted
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &payment, nil
}

func (r *fundraiserRepository) ListPayments(ctx context.Context, id int64) ([]Payment, error) {
	payments, err := gorm.G[model.FundraiserPayment](r.db).
		Preload("Child", nil).
		Preload("Transfer", nil).
		Where("fundraiser_id = ?", id).
		Order("id DESC").
		Find(ctx)
	if err != nil {
		return nil, err
	}

	wallets := make([]int64, 0, len(payments))
	for _, p := range payments {
		wallets = append(wallets, p.PayerWalletID())
	}
	users, err := gorm.G[model.User](r.db).
		Where("wallet_account_id IN ?", wallets).
		Find(ctx)
	if err != nil {
		return nil, err
	}
	byWallet := make(map[int64]model.User, len(users))
	for _, u := range users {
		byWallet[*u.WalletAccountID] = u
	}

	list := make([]Payment, 0, len(payments))
	for _, p := range payments {
		list = append(list, Payment{FundraiserPayment: p, PaidBy: byWallet[p.PayerWalletID()]})
	}
	return list, nil
}

func lockFundraiser(ctx context.Context, tx *gorm.DB, id int64) (model.Fundraiser, error) {
	return gorm.G[model.Fundraiser](
		tx,
		clause.Locking{Strength: clause.LockingStrengthUpdate},
	).
		Where("id = ?", id).
		First(ctx)
}

func paidFor(tx *gorm.DB, fundraiserID, childID int64) (int64, error) {
	var paid int64
	err := tx.
		Model(&model.FundraiserPayment{}).
		Select("coalesce(sum(amount), 0)").
		Where("fundraiser_id = ? AND child_id = ?", fundraiserID, childID).
		Scan(&paid).
		Error
	return paid, err
}

func RefundRemovedChild(ctx context.Context, tx *gorm.DB, classID, childID int64) error {
	fundraisers, err := gorm.G[model.Fundraiser](
		tx,
		clause.Locking{Strength: clause.LockingStrengthUpdate},
	).
		Where("class_id = ?", classID).
		Order("id").
		Find(ctx)
	if err != nil {
		return err
	}
	for _, f := range fundraisers {
		paid, err := paidFor(tx, f.ID, childID)
		if err != nil {
			return err
		}
		if paid == 0 {
			continue
		}
		if err := refundChild(ctx, tx, f, childID, paid); err != nil {
			return err
		}
	}
	return nil
}

func refundOverpaid(ctx context.Context, tx *gorm.DB, f model.Fundraiser) error {
	var overpaid []struct {
		ChildID int64
		Amount  int64
	}
	err := tx.
		Model(&model.FundraiserPayment{}).
		Select("child_id, sum(amount) AS amount").
		Where("fundraiser_id = ?", f.ID).
		Group("child_id").
		Having("sum(amount) > ?", f.AmountPerChild).
		Order("child_id").
		Scan(&overpaid).
		Error
	if err != nil {
		return err
	}
	for _, c := range overpaid {
		if err := refundChild(ctx, tx, f, c.ChildID, c.Amount-f.AmountPerChild); err != nil {
			return err
		}
	}
	return nil
}

func refundChild(ctx context.Context, tx *gorm.DB, f model.Fundraiser, childID, amount int64) error {
	payments, err := gorm.G[model.FundraiserPayment](tx).
		Preload("Transfer", nil).
		Where("fundraiser_id = ? AND child_id = ?", f.ID, childID).
		Order("id").
		Find(ctx)
	if err != nil {
		return err
	}

	var wallets []int64
	paidByWallet := make(map[int64]int64)
	for _, p := range payments {
		wallet := p.PayerWalletID()
		if _, ok := paidByWallet[wallet]; !ok {
			wallets = append(wallets, wallet)
		}
		paidByWallet[wallet] += p.Amount
	}
	paid := make([]int64, len(wallets))
	for i, wallet := range wallets {
		paid[i] = paidByWallet[wallet]
	}
	shares := util.SplitProportionally(amount, paid)

	child, err := gorm.G[model.Child](tx).
		Where("id = ?", childID).
		First(ctx)
	if err != nil {
		return err
	}

	l := ledger.New(tx)
	for i, wallet := range wallets {
		if shares[i] == 0 {
			continue
		}
		transfer, err := l.Transfer(ctx, ledger.TransferParams{
			FromAccountID: f.AccountID,
			ToAccountID:   wallet,
			Amount:        shares[i],
			Kind:          model.TransferKindTransfer,
			Title:         f.Goal,
			Details:       "Refund for " + child.FirstName + " " + child.LastName,
		})
		if err != nil {
			return err
		}
		refund := model.FundraiserPayment{
			FundraiserID: f.ID,
			ChildID:      childID,
			TransferID:   transfer.ID,
			Amount:       -shares[i],
		}
		if err := gorm.G[model.FundraiserPayment](tx).Create(ctx, &refund); err != nil {
			return err
		}
	}
	return nil
}
