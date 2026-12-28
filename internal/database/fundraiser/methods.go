package fundraiser

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	WithTotals = `fundraisers.*,
		(SELECT count(*) FROM (
			SELECT child_id FROM class_memberships WHERE class_id = fundraisers.class_id AND joined_at IS NOT NULL
			UNION
			SELECT child_id FROM fundraiser_payments WHERE fundraiser_id = fundraisers.id AND NOT is_closing_refund GROUP BY child_id HAVING sum(amount) > 0
		) AS children_of_fundraiser) AS children_count,
		(SELECT coalesce(sum(amount), 0) FROM fundraiser_payments WHERE fundraiser_id = fundraisers.id AND NOT is_closing_refund) AS collected_amount,
		(SELECT coalesce(sum(amount), 0) FROM fundraiser_payouts WHERE fundraiser_id = fundraisers.id) AS paid_out_amount,
		` + Blocked + ` AS is_blocked`

	visibleTo = `fundraisers.class_id IN (SELECT id FROM classes WHERE treasurer_id = @user OR id IN (
		SELECT class_id FROM class_memberships WHERE joined_at IS NOT NULL AND child_id IN (SELECT child_id FROM child_parents WHERE user_id = @user)))`

	activeMembershipOf = `joined_at IS NOT NULL AND class_id = (SELECT class_id FROM fundraisers WHERE id = ?)`

	activeChildOf = `id IN (SELECT child_id FROM class_memberships WHERE ` + activeMembershipOf + `)`

	paidChildOf = `id IN (SELECT child_id FROM fundraiser_payments WHERE fundraiser_id = ? AND NOT is_closing_refund GROUP BY child_id HAVING sum(amount) > 0)`

	refundablePayments = `child_id = ? AND fundraiser_id IN (SELECT id FROM fundraisers WHERE class_id = ? AND closed_at IS NULL
		AND (SELECT coalesce(sum(amount), 0) FROM fundraiser_payouts WHERE fundraiser_id = fundraisers.id) = 0
		AND NOT ` + Blocked + `)`
)

func (repo *fundraiserRepository) Create(ctx context.Context, f fundraisermodel.Fundraiser) (*fundraisermodel.Fundraiser, error) {
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		account, err := ledger.New(tx).CreateAccount(ctx)
		if err != nil {
			return err
		}
		f.AccountID = account.ID
		return gorm.G[fundraisermodel.Fundraiser](tx).Create(ctx, &f)
	})
	if err != nil {
		return nil, err
	}
	return repo.get(ctx, f.ID)
}

func (repo *fundraiserRepository) ListForUser(ctx context.Context, userID int64) ([]fundraisermodel.Fundraiser, error) {
	return repo.withTotals().
		Where(visibleTo, sql.Named("user", userID)).
		Order("id DESC").
		Find(ctx)
}

// OpenAtOrAfter includes open fundraisers and those closed on or after the cutoff.
func OpenAtOrAfter(since time.Time) clause.Expr {
	return gorm.Expr("(closed_at IS NULL OR closed_at >= ?)", since)
}

func (repo *fundraiserRepository) ListForClassSince(ctx context.Context, classID int64, since time.Time) ([]fundraisermodel.Fundraiser, error) {
	return repo.withTotals().
		Where("class_id = ?", classID).
		Where(OpenAtOrAfter(since)).
		Order("id DESC").
		Find(ctx)
}

func (repo *fundraiserRepository) GetForUser(ctx context.Context, id, userID int64) (*fundraisermodel.Fundraiser, error) {
	f, err := repo.withTotals().
		Where("id = ?", id).
		Where(visibleTo, sql.Named("user", userID)).
		First(ctx)
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func (repo *fundraiserRepository) get(ctx context.Context, id int64) (*fundraisermodel.Fundraiser, error) {
	f, err := repo.withTotals().
		Where("id = ?", id).
		First(ctx)
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func (repo *fundraiserRepository) withTotals() gorm.ChainInterface[fundraisermodel.Fundraiser] {
	return gorm.G[fundraisermodel.Fundraiser](repo.db).
		Select(WithTotals).
		Preload("Class", nil).
		Preload("Account", nil)
}

func (repo *fundraiserRepository) Update(ctx context.Context, id int64, details fundraisermodel.Fundraiser) (*fundraisermodel.Fundraiser, error) {
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := lockOpenFundraiser(ctx, tx, id); err != nil {
			return err
		}
		return tx.
			Model(&fundraisermodel.Fundraiser{ID: id}).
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
	return repo.get(ctx, id)
}

func (repo *fundraiserRepository) ListChildren(ctx context.Context, id int64) ([]Child, error) {
	children, err := gorm.G[model.Child](repo.db).
		Preload("Membership", func(db gorm.PreloadBuilder) error {
			db.Where(activeMembershipOf, id)
			return nil
		}).
		Where(activeChildOf, id).
		Or(paidChildOf, id).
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
		Model(&fundraisermodel.Payment{}).
		Select("child_id, sum(amount) AS amount").
		Where("fundraiser_id = ? AND NOT is_closing_refund", id).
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
		list = append(list, Child{
			Child:      c,
			PaidAmount: paidByChild[c.ID],
			HasLeft:    c.Membership == nil,
		})
	}
	return list, nil
}

func (repo *fundraiserRepository) SetLogoID(ctx context.Context, id int64, logoID *string) (*string, error) {
	var old fundraisermodel.Fundraiser
	err := gorm.G[fundraisermodel.Fundraiser](repo.db).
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
		if params.Amount > remaining {
			return ErrOverpayment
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

		transfer, err := ledger.New(tx).Transfer(ctx, ledger.TransferParams{
			FromAccountID: *payer.WalletAccountID,
			ToAccountID:   f.AccountID,
			Amount:        params.Amount,
			Kind:          model.TransferKindTransfer,
			Title:         f.Goal,
			Details:       "Payment for " + child.FirstName + " " + child.LastName,
		})
		if err != nil {
			return err
		}

		payment.Payment = fundraisermodel.Payment{
			FundraiserID: f.ID,
			ChildID:      child.ID,
			TransferID:   transfer.ID,
			Amount:       params.Amount,
		}
		if err := gorm.G[fundraisermodel.Payment](tx).Create(ctx, &payment.Payment); err != nil {
			return err
		}
		payment.Fundraiser, payment.Child, payment.Transfer, payment.PaidBy = f, child, *transfer, payer
		payment.PaidAmount = paid + params.Amount
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &payment, nil
}

// Bound IN lists independently of the number of transfers in a report.
const idBatchSize = 1000

func (repo *fundraiserRepository) ListPayments(ctx context.Context, id int64) ([]PaymentWithPayer, error) {
	return repo.listPayments(ctx, "fundraiser_id = ?", id)
}

func (repo *fundraiserRepository) ListPaymentsForChild(ctx context.Context, childID int64, fundraiserIDs []int64) ([]PaymentWithPayer, error) {
	var payments []PaymentWithPayer
	for ids := range slices.Chunk(fundraiserIDs, idBatchSize) {
		batch, err := repo.listPayments(ctx, "child_id = ? AND fundraiser_id IN ?", childID, ids)
		if err != nil {
			return nil, err
		}
		// Avoid copying the entire history when all fundraisers fit in one query.
		if len(ids) == len(fundraiserIDs) {
			return batch, nil
		}
		payments = append(payments, batch...)
	}
	return payments, nil
}

func (repo *fundraiserRepository) listPayments(ctx context.Context, filter string, args ...any) ([]PaymentWithPayer, error) {
	payments, err := gorm.G[fundraisermodel.Payment](repo.db).
		Joins(clause.Has("Child"), nil).
		Joins(clause.Has("Transfer"), nil).
		Where(filter, args...).
		Order("fundraiser_payments.id DESC").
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

	list := make([]PaymentWithPayer, 0, len(payments))
	for _, p := range payments {
		list = append(list, PaymentWithPayer{Payment: p, PaidBy: byWallet[p.PayerWalletID()]})
	}
	return list, nil
}

func (repo *fundraiserRepository) usersByWallet(ctx context.Context, walletIDs []int64) (map[int64]model.User, error) {
	slices.Sort(walletIDs)
	walletIDs = slices.Compact(walletIDs)
	byWallet := make(map[int64]model.User, len(walletIDs))
	for ids := range slices.Chunk(walletIDs, idBatchSize) {
		users, err := gorm.G[model.User](repo.db).
			Where("wallet_account_id IN ?", ids).
			Find(ctx)
		if err != nil {
			return nil, err
		}
		for _, user := range users {
			byWallet[*user.WalletAccountID] = user
		}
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
		paidOut, err := paidOutOf(tx, fundraiser.ID)
		if err != nil {
			return err
		}
		if paidOut > 0 {
			return ErrMoneyPaidOut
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
		withdrawn, err := transferBackToPayers(ctx, tx, fundraiser, childPayments.child, []payerAmount{paidByPayer}, reasonWithdrawal)
		if err != nil {
			return err
		}
		stillPaid, err := paidFor(tx, fundraiser.ID, childPayments.child.ID)
		if err != nil {
			return err
		}

		withdrawal.Payment = withdrawn[0]
		withdrawal.Fundraiser, withdrawal.Child, withdrawal.PaidBy = fundraiser, childPayments.child, payer
		withdrawal.PaidAmount = stillPaid
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &withdrawal, nil
}

func lockOpenFundraiser(ctx context.Context, tx *gorm.DB, id int64) (fundraisermodel.Fundraiser, error) {
	fundraiser, err := gorm.G[fundraisermodel.Fundraiser](
		tx,
		clause.Locking{Strength: clause.LockingStrengthUpdate},
	).
		Where("id = ?", id).
		First(ctx)
	if err != nil {
		return fundraisermodel.Fundraiser{}, err
	}
	if fundraiser.ClosedAt != nil {
		return fundraisermodel.Fundraiser{}, ErrClosed
	}
	// Checked after locking: the locking query would miss a block saved while it waited for the lock.
	blocked, err := gorm.G[fundraisermodel.Fundraiser](tx).Where("id = ?", id).Where(Blocked).Count(ctx, "*")
	if err != nil {
		return fundraisermodel.Fundraiser{}, err
	}
	if blocked > 0 {
		return fundraisermodel.Fundraiser{}, ErrBlocked
	}
	return fundraiser, nil
}

func paidFor(tx *gorm.DB, fundraiserID, childID int64) (int64, error) {
	var paid int64
	err := tx.
		Model(&fundraisermodel.Payment{}).
		Select("coalesce(sum(amount), 0)").
		Where("fundraiser_id = ? AND child_id = ?", fundraiserID, childID).
		Scan(&paid).
		Error
	return paid, err
}

func RefundRemovedChild(ctx context.Context, tx *gorm.DB, classID, childID int64) error {
	fundraisers, err := gorm.G[fundraisermodel.Fundraiser](
		tx,
		clause.Locking{Strength: clause.LockingStrengthUpdate},
	).
		Where("class_id = ? AND closed_at IS NULL", classID).
		Order("id").
		Find(ctx)
	if err != nil {
		return err
	}
	payments, err := findPayments(ctx, tx, refundablePayments, childID, classID)
	if err != nil {
		return err
	}
	if err := lockPayerWallets(ctx, tx, payments); err != nil {
		return err
	}

	paymentsOfFundraiser := make(map[int64][]fundraisermodel.Payment)
	for _, payment := range payments {
		paymentsOfFundraiser[payment.FundraiserID] = append(paymentsOfFundraiser[payment.FundraiserID], payment)
	}
	for _, fundraiser := range fundraisers {
		for _, childPayments := range groupByChildAndPayer(paymentsOfFundraiser[fundraiser.ID]) {
			_, err := transferBackToPayers(ctx, tx, fundraiser, childPayments.child, childPayments.payers, reasonChildRemoved)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func lockPayerWallets(ctx context.Context, tx *gorm.DB, payments []fundraisermodel.Payment) error {
	if len(payments) == 0 {
		return nil
	}
	walletIDs := make([]int64, 0, len(payments))
	for _, payment := range payments {
		walletIDs = append(walletIDs, payment.PayerWalletID())
	}
	_, err := gorm.G[model.Account](tx, clause.Locking{Strength: clause.LockingStrengthUpdate}).
		Where("id IN ?", walletIDs).
		Order("id").
		Find(ctx)
	return err
}

func findPayments(ctx context.Context, tx *gorm.DB, query string, args ...any) ([]fundraisermodel.Payment, error) {
	return gorm.G[fundraisermodel.Payment](tx).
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

func groupByChildAndPayer(payments []fundraisermodel.Payment) []paymentsForChild {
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

func (childPayments *paymentsForChild) amountPaidBy(walletID int64) payerAmount {
	for _, payer := range childPayments.payers {
		if payer.walletID == walletID {
			return payer
		}
	}
	return payerAmount{walletID: walletID}
}

type refundReason string

const (
	reasonWithdrawal   refundReason = "Withdrawal"
	reasonChildRemoved refundReason = "Refund"
	reasonClosing      refundReason = "Closing refund"
)

func transferBackToPayers(ctx context.Context, tx *gorm.DB, fundraiser fundraisermodel.Fundraiser, child model.Child, payers []payerAmount, reason refundReason) ([]fundraisermodel.Payment, error) {
	details := string(reason) + " for " + child.FirstName + " " + child.LastName
	var transferredBack []fundraisermodel.Payment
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
		payment := fundraisermodel.Payment{
			FundraiserID:    fundraiser.ID,
			ChildID:         child.ID,
			TransferID:      transfer.ID,
			Amount:          -payer.amount,
			IsClosingRefund: reason == reasonClosing,
		}
		if err := gorm.G[fundraisermodel.Payment](tx).Create(ctx, &payment); err != nil {
			return nil, err
		}
		transferredBack = append(transferredBack, payment)
	}
	return transferredBack, nil
}
