package wallet

import (
	"strings"
	"time"

	"school-money-posix/backend/internal/database/wallet"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/util"
)

const defaultTransferTitle = "Withdrawal to bank account"

type PaymentMethod string

const (
	MethodBLIK     PaymentMethod = "blik"
	MethodCard     PaymentMethod = "card"
	MethodTransfer PaymentMethod = "transfer"
)

const topUpTitle = "Wallet top-up"

var topUpDetails = map[PaymentMethod]string{
	MethodBLIK:     "BLIK",
	MethodCard:     "Card",
	MethodTransfer: "Bank transfer",
}

type TopUpRequest struct {
	Amount int64         `json:"amount" binding:"required,gt=0,lte=10000000" example:"10000"`
	Method PaymentMethod `json:"method" binding:"required,oneof=blik card transfer" enums:"blik,card,transfer"`
}

func (r TopUpRequest) details() string {
	return topUpDetails[r.Method]
}

type ExternalTransferRequest struct {
	Amount int64  `json:"amount" binding:"required,gte=100" example:"5000"`
	Title  string `json:"title" binding:"max=140" example:"Withdrawal to bank account"`
}

func (r ExternalTransferRequest) transferTitle() string {
	if title := strings.TrimSpace(r.Title); title != "" {
		return title
	}
	return defaultTransferTitle
}

type WalletResponse struct {
	IBAN    string `json:"iban" example:"PL27999000001234567890123456"`
	Balance int64  `json:"balance" example:"24500"`
}

func newWalletResponse(a *model.Account) WalletResponse {
	return WalletResponse{IBAN: a.IBAN, Balance: a.Balance}
}

type TransactionStatus string

const (
	StatusPending   TransactionStatus = "pending"
	StatusCompleted TransactionStatus = "completed"
)

type TransactionResponse struct {
	ID        int64              `json:"id"`
	Kind      model.TransferKind `json:"kind" enums:"deposit,withdrawal,transfer"`
	Direction string             `json:"direction" enums:"in,out"`
	Status    TransactionStatus  `json:"status" enums:"pending,completed"`
	Amount    int64              `json:"amount" example:"5000"`
	Title     string             `json:"title" example:"Wallet top-up"`
	Details   *string            `json:"details" example:"BLIK"`
	CreatedAt time.Time          `json:"createdAt"`
}

func newTransactionResponse(t model.Transfer, accountID int64, now time.Time) TransactionResponse {
	direction := "out"
	if t.ToAccountID != nil && *t.ToAccountID == accountID {
		direction = "in"
	}

	// A transfer to an outside bank counts as booked only after the next business day.
	status := StatusCompleted
	if t.Kind == model.TransferKindWithdrawal && now.Before(util.SettlementTime(t.CreatedAt)) {
		status = StatusPending
	}

	var details *string
	if t.Details != "" {
		details = &t.Details
	}
	return TransactionResponse{ID: t.ID, Kind: t.Kind, Direction: direction, Status: status, Amount: t.Amount, Title: t.Title, Details: details, CreatedAt: t.CreatedAt}
}

type TransactionsResponse struct {
	Items []TransactionResponse `json:"items"`
	Total int64                 `json:"total"`
}

func newTransactionsResponse(page *wallet.Transactions, now time.Time) TransactionsResponse {
	items := make([]TransactionResponse, 0, len(page.Items))
	for _, t := range page.Items {
		items = append(items, newTransactionResponse(t, page.AccountID, now))
	}
	return TransactionsResponse{Items: items, Total: page.Total}
}

type TransactionsQuery struct {
	Limit     int    `form:"limit,default=20" binding:"min=1,max=100"`
	Offset    int    `form:"offset" binding:"min=0"`
	Direction string `form:"direction" binding:"omitempty,oneof=in out"`
}
