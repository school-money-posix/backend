package fundraiser

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/util"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	withTotals = `fundraisers.*,
		(SELECT count(*) FROM class_memberships WHERE class_id = fundraisers.class_id AND joined_at IS NOT NULL) AS children_count,
		(SELECT coalesce(sum(amount), 0) FROM fundraiser_payments WHERE fundraiser_id = fundraisers.id) AS collected_amount,
		(SELECT coalesce(sum(amount), 0) FROM fundraiser_payouts WHERE fundraiser_id = fundraisers.id) AS paid_out_amount`

	visibleTo = `fundraisers.class_id IN (SELECT id FROM classes WHERE treasurer_id = @user OR id IN (
		SELECT class_id FROM class_memberships WHERE joined_at IS NOT NULL AND child_id IN (SELECT child_id FROM child_parents WHERE user_id = @user)))`

	activeChildOf = `id IN (SELECT child_id FROM class_memberships WHERE joined_at IS NOT NULL AND class_id = (SELECT class_id FROM fundraisers WHERE id = ?))`

	childPaymentsInClass = `child_id = ? AND fundraiser_id IN (SELECT id FROM fundraisers WHERE class_id = ?)`
)

func (repo *fundraiserRepository) Create(ctx context.Context, f model.Fundraiser) (*model.Fundraiser, error) {
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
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
	return repo.get(ctx, f.ID)
}

func (repo *fundraiserRepository) ListForUser(ctx context.Context, userID int64) ([]model.Fundraiser, error) {
	return repo.withTotals().
		Where(visibleTo, sql.Named("user", userID)).
		Order("id DESC").
		Find(ctx)
}

func (repo *fundraiserRepository) GetForUser(ctx context.Context, id, userID int64) (*model.Fundraiser, error) {
	f, err := repo.withTotals().
		Where("id = ?", id).
		Where(visibleTo, sql.Named("user", userID)).
		First(ctx)
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func (repo *fundraiserRepository) get(ctx context.Context, id int64) (*model.Fundraiser, error) {
	f, err := repo.withTotals().
		Where("id = ?", id).
		First(ctx)
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func (repo *fundraiserRepository) withTotals() gorm.ChainInterface[model.Fundraiser] {
	return gorm.G[model.Fundraiser](repo.db).
		Select(withTotals).
		Preload("Class", nil).
		Preload("Account", nil)
}

func (repo *fundraiserRepository) Update(ctx context.Context, id int64, details model.Fundraiser) (*model.Fundraiser, error) {
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		f, err := lockOpenFundraiser(ctx, tx, id)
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
	return repo.get(ctx, id)
}

func (repo *fundraiserRepository) ListChildren(ctx context.Context, id int64) ([]Child, error) {
	children, err := gorm.G[model.Child](repo.db).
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
	err = repo.db.WithContext(ctx).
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

func (repo *fundraiserRepository) SetLogoID(ctx context.Context, id int64, logoID *string) (*string, error) {
	var old model.Fundraiser
	err := gorm.G[model.Fundraiser](repo.db).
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

func (repo *fundraiserRepository) Pay(ctx context.Context, params PayParams) (*PayResult, error) {
	var payment PayResult
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		f, err := lockOpenFundraiser(ctx, tx, params.FundraiserID)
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

func (repo *fundraiserRepository) ListPayments(ctx context.Context, id int64) ([]Payment, error) {
	payments, err := gorm.G[model.FundraiserPayment](repo.db).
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
	byWallet, err := repo.usersByWallet(ctx, wallets)
	if err != nil {
		return nil, err
	}

	list := make([]Payment, 0, len(payments))
	for _, p := range payments {
		list = append(list, Payment{FundraiserPayment: p, PaidBy: byWallet[p.PayerWalletID()]})
	}
	return list, nil
}

func (repo *fundraiserRepository) usersByWallet(ctx context.Context, walletIDs []int64) (map[int64]model.User, error) {
	users, err := gorm.G[model.User](repo.db).
		Where("wallet_account_id IN ?", walletIDs).
		Find(ctx)
	if err != nil {
		return nil, err
	}
	byWallet := make(map[int64]model.User, len(users))
	for _, user := range users {
		byWallet[*user.WalletAccountID] = user
	}
	return byWallet, nil
}

func (repo *fundraiserRepository) Withdraw(ctx context.Context, params WithdrawParams) (*WithdrawResult, error) {
	var withdrawal WithdrawResult
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		fundraiser, err := lockOpenFundraiser(ctx, tx, params.FundraiserID)
		if err != nil {
			return err
		}
		payer, err := gorm.G[model.User](tx).
			Where("id = ?", params.PaidByID).
			First(ctx)
		if err != nil {
			return err
		}
		payments, err := findPayments(ctx, tx, "fundraiser_id = ? AND child_id = ?", fundraiser.ID, params.ChildID)
		if err != nil {
			return err
		}
		if payer.WalletAccountID == nil || len(payments) == 0 {
			return ErrNothingToWithdraw
		}

		childPayments := groupByChildAndPayer(payments)[0]
		paidByPayer := childPayments.amountPaidBy(*payer.WalletAccountID)
		if paidByPayer.amount <= 0 {
			return ErrNothingToWithdraw
		}
		withdrawn, err := transferBackToPayers(ctx, tx, fundraiser, childPayments.child, []payerAmount{paidByPayer}, "Withdrawal")
		if err != nil {
			return err
		}
		stillPaid, err := paidFor(tx, fundraiser.ID, childPayments.child.ID)
		if err != nil {
			return err
		}

		withdrawal.FundraiserPayment = withdrawn[0]
		withdrawal.Fundraiser, withdrawal.Child, withdrawal.PaidBy = fundraiser, childPayments.child, payer
		withdrawal.PaidAmount = stillPaid
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &withdrawal, nil
}

func lockOpenFundraiser(ctx context.Context, tx *gorm.DB, id int64) (model.Fundraiser, error) {
	fundraiser, err := gorm.G[model.Fundraiser](
		tx,
		clause.Locking{Strength: clause.LockingStrengthUpdate},
	).
		Where("id = ?", id).
		First(ctx)
	if err != nil {
		return model.Fundraiser{}, err
	}
	if fundraiser.ClosedAt != nil {
		return model.Fundraiser{}, ErrClosed
	}
	return fundraiser, nil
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
		Where("class_id = ? AND closed_at IS NULL", classID).
		Order("id").
		Find(ctx)
	if err != nil {
		return err
	}
	payments, err := findPayments(ctx, tx, childPaymentsInClass, childID, classID)
	if err != nil {
		return err
	}

	paymentsOfFundraiser := make(map[int64][]model.FundraiserPayment)
	for _, payment := range payments {
		paymentsOfFundraiser[payment.FundraiserID] = append(paymentsOfFundraiser[payment.FundraiserID], payment)
	}
	for _, fundraiser := range fundraisers {
		for _, childPayments := range groupByChildAndPayer(paymentsOfFundraiser[fundraiser.ID]) {
			_, err := transferBackToPayers(ctx, tx, fundraiser, childPayments.child, childPayments.payers, "Refund")
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func refundOverpaid(ctx context.Context, tx *gorm.DB, fundraiser model.Fundraiser) error {
	payments, err := findPayments(ctx, tx, "fundraiser_id = ?", fundraiser.ID)
	if err != nil {
		return err
	}
	for _, childPayments := range groupByChildAndPayer(payments) {
		excess := childPayments.totalPaid() - fundraiser.AmountPerChild
		if excess <= 0 {
			continue
		}
		refunds := childPayments.splitAmongPayers(excess)
		if _, err := transferBackToPayers(ctx, tx, fundraiser, childPayments.child, refunds, "Refund"); err != nil {
			return err
		}
	}
	return nil
}

func findPayments(ctx context.Context, tx *gorm.DB, query string, args ...any) ([]model.FundraiserPayment, error) {
	return gorm.G[model.FundraiserPayment](tx).
		Preload("Child", nil).
		Preload("Transfer", nil).
		Where(query, args...).
		Order("id").
		Find(ctx)
}

type payerAmount struct {
	walletID int64
	amount   int64
}

type paymentsForChild struct {
	child  model.Child
	payers []payerAmount
}

func groupByChildAndPayer(payments []model.FundraiserPayment) []paymentsForChild {
	var grouped []paymentsForChild
	positions := make(map[int64]int)
	for _, payment := range payments {
		position, seen := positions[payment.ChildID]
		if !seen {
			position = len(grouped)
			positions[payment.ChildID] = position
			grouped = append(grouped, paymentsForChild{child: payment.Child})
		}
		grouped[position].addToPayer(payment.PayerWalletID(), payment.Amount)
	}
	return grouped
}

func (childPayments *paymentsForChild) addToPayer(walletID, amount int64) {
	for position := range childPayments.payers {
		if childPayments.payers[position].walletID == walletID {
			childPayments.payers[position].amount += amount
			return
		}
	}
	childPayments.payers = append(childPayments.payers, payerAmount{walletID: walletID, amount: amount})
}

func (childPayments *paymentsForChild) totalPaid() int64 {
	var total int64
	for _, payer := range childPayments.payers {
		total += payer.amount
	}
	return total
}

func (childPayments *paymentsForChild) splitAmongPayers(amount int64) []payerAmount {
	paid := make([]int64, 0, len(childPayments.payers))
	for _, payer := range childPayments.payers {
		paid = append(paid, payer.amount)
	}
	shares := util.SplitProportionally(amount, paid)

	split := slices.Clone(childPayments.payers)
	for position := range split {
		split[position].amount = shares[position]
	}
	return split
}

func (childPayments *paymentsForChild) amountPaidBy(walletID int64) payerAmount {
	for _, payer := range childPayments.payers {
		if payer.walletID == walletID {
			return payer
		}
	}
	return payerAmount{walletID: walletID}
}

func transferBackToPayers(ctx context.Context, tx *gorm.DB, fundraiser model.Fundraiser, child model.Child, payers []payerAmount, reason string) ([]model.FundraiserPayment, error) {
	details := reason + " for " + child.FirstName + " " + child.LastName
	var transferredBack []model.FundraiserPayment
	for _, payer := range payers {
		if payer.amount == 0 {
			continue
		}
		transfer, err := ledger.New(tx).Transfer(ctx, ledger.TransferParams{
			FromAccountID: fundraiser.AccountID,
			ToAccountID:   payer.walletID,
			Amount:        payer.amount,
			Kind:          model.TransferKindTransfer,
			Title:         fundraiser.Goal,
			Details:       details,
		})
		if err != nil {
			return nil, err
		}
		payment := model.FundraiserPayment{
			FundraiserID: fundraiser.ID,
			ChildID:      child.ID,
			TransferID:   transfer.ID,
			Amount:       -payer.amount,
		}
		if err := gorm.G[model.FundraiserPayment](tx).Create(ctx, &payment); err != nil {
			return nil, err
		}
		transferredBack = append(transferredBack, payment)
	}
	return transferredBack, nil
}
