package fundraisers

import (
	"errors"
	"strings"
	"time"

	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers/avatar"
	"school-money-posix/backend/internal/storage"
)

type FundraiserRequest struct {
	Goal           string `json:"goal" binding:"required,max=100" example:"Theatre trip"`
	Description    string `json:"description" binding:"required,max=1000" example:"Tickets for the play and the bus to the theatre"`
	StartDate      string `json:"startDate" binding:"required" example:"2027-01-10"`
	EndDate        string `json:"endDate" binding:"required" example:"2027-01-31"`
	AmountPerChild int64  `json:"amountPerChild" binding:"required,gt=0,lte=10000000" example:"4500"`
}

func (r FundraiserRequest) toFundraiser() (model.Fundraiser, error) {
	f := model.Fundraiser{
		Goal:           strings.TrimSpace(r.Goal),
		Description:    strings.TrimSpace(r.Description),
		AmountPerChild: r.AmountPerChild,
	}
	if f.Goal == "" || f.Description == "" {
		return f, errors.New("goal and description must not be blank")
	}

	startDate, err := time.Parse(time.DateOnly, r.StartDate)
	if err != nil {
		return f, errors.New("startDate must be a date in YYYY-MM-DD format")
	}
	endDate, err := time.Parse(time.DateOnly, r.EndDate)
	if err != nil {
		return f, errors.New("endDate must be a date in YYYY-MM-DD format")
	}
	if endDate.Before(startDate) {
		return f, errors.New("endDate must not be before startDate")
	}
	f.StartDate, f.EndDate = startDate, endDate
	return f, nil
}

type CreateFundraiserRequest struct {
	ClassID int64 `json:"classId" binding:"required"`
	FundraiserRequest
}

type ClassResponse struct {
	ID   int64  `json:"id"`
	Name string `json:"name" example:"3B"`
}

type FundraiserResponse struct {
	ID              int64         `json:"id"`
	Class           ClassResponse `json:"class"`
	Goal            string        `json:"goal" example:"Theatre trip"`
	Description     string        `json:"description" example:"Tickets for the play and the bus to the theatre"`
	LogoURL         *string       `json:"logoUrl"`
	StartDate       string        `json:"startDate" example:"2027-01-10"`
	EndDate         string        `json:"endDate" example:"2027-01-31"`
	AmountPerChild  int64         `json:"amountPerChild" example:"4500"`
	ChildrenCount   int64         `json:"childrenCount" example:"3"`
	TargetAmount    int64         `json:"targetAmount" example:"13500"`
	CollectedAmount int64         `json:"collectedAmount" example:"8000"`
	PaidOutAmount   int64         `json:"paidOutAmount" example:"3000"`
	IBAN            string        `json:"iban" example:"PL27999000001234567890123456"`
	Balance         int64         `json:"balance" example:"5000"`
	ClosedAt        *time.Time    `json:"closedAt"`
	IsTreasurer     bool          `json:"isTreasurer"`
}

func NewFundraiserResponse(f *model.Fundraiser, userID int64, store storage.Storage) FundraiserResponse {
	return FundraiserResponse{
		ID:              f.ID,
		Class:           ClassResponse{ID: f.Class.ID, Name: f.Class.Name},
		Goal:            f.Goal,
		Description:     f.Description,
		LogoURL:         avatar.URL(store, f.LogoID),
		StartDate:       f.StartDate.Format(time.DateOnly),
		EndDate:         f.EndDate.Format(time.DateOnly),
		AmountPerChild:  f.AmountPerChild,
		ChildrenCount:   f.ChildrenCount,
		TargetAmount:    f.TargetAmount(),
		CollectedAmount: f.CollectedAmount,
		PaidOutAmount:   f.PaidOutAmount,
		IBAN:            f.Account.IBAN,
		Balance:         f.Account.Balance,
		ClosedAt:        f.ClosedAt,
		IsTreasurer:     f.Class.TreasurerID == userID,
	}
}

type PaymentStatus string

const (
	PaymentStatusUnpaid  PaymentStatus = "unpaid"
	PaymentStatusPartial PaymentStatus = "partial"
	PaymentStatusPaid    PaymentStatus = "paid"
)

func paymentStatus(paidAmount, amountPerChild int64) PaymentStatus {
	switch {
	case paidAmount >= amountPerChild:
		return PaymentStatusPaid
	case paidAmount > 0:
		return PaymentStatusPartial
	default:
		return PaymentStatusUnpaid
	}
}

type PersonResponse struct {
	ID        int64   `json:"id"`
	FirstName string  `json:"firstName"`
	LastName  string  `json:"lastName"`
	AvatarURL *string `json:"avatarUrl"`
}

func newChildResponse(c *model.Child, store storage.Storage) PersonResponse {
	return PersonResponse{ID: c.ID, FirstName: c.FirstName, LastName: c.LastName, AvatarURL: avatar.URL(store, c.AvatarID)}
}

func newUserResponse(u *model.User, store storage.Storage) PersonResponse {
	return PersonResponse{ID: u.ID, FirstName: u.FirstName, LastName: u.LastName, AvatarURL: avatar.URL(store, u.AvatarID)}
}

type ChildResponse struct {
	PersonResponse
	PaidAmount int64         `json:"paidAmount" example:"3500"`
	Status     PaymentStatus `json:"status" enums:"unpaid,partial,paid"`
}

type FundraiserDetailsResponse struct {
	FundraiserResponse
	Children []ChildResponse `json:"children"`
}

func NewFundraiserDetailsResponse(f *model.Fundraiser, children []fundraiser.Child, userID int64, store storage.Storage) FundraiserDetailsResponse {
	resp := FundraiserDetailsResponse{
		FundraiserResponse: NewFundraiserResponse(f, userID, store),
		Children:           make([]ChildResponse, 0, len(children)),
	}
	for i := range children {
		c := &children[i]
		resp.Children = append(resp.Children, ChildResponse{
			PersonResponse: newChildResponse(&c.Child, store),
			PaidAmount:     c.PaidAmount,
			Status:         paymentStatus(c.PaidAmount, f.AmountPerChild),
		})
	}
	return resp
}

type PayRequest struct {
	ChildID int64 `json:"childId" binding:"required"`
	Amount  int64 `json:"amount" binding:"required,gt=0,lte=10000000" example:"5000"`
}

type PaymentResponse struct {
	ID        int64          `json:"id"`
	Child     PersonResponse `json:"child"`
	PaidBy    PersonResponse `json:"paidBy"`
	Amount    int64          `json:"amount" example:"3500"`
	CreatedAt time.Time      `json:"createdAt"`
}

func NewPaymentResponse(p *fundraiser.Payment, store storage.Storage) PaymentResponse {
	return PaymentResponse{
		ID:        p.ID,
		Child:     newChildResponse(&p.Child, store),
		PaidBy:    newUserResponse(&p.PaidBy, store),
		Amount:    p.Amount,
		CreatedAt: p.CreatedAt,
	}
}

type PayResponse struct {
	PaymentResponse
	Change     int64         `json:"change" example:"1500"`
	PaidAmount int64         `json:"paidAmount" example:"4500"`
	Status     PaymentStatus `json:"status" enums:"unpaid,partial,paid"`
}

func NewPayResponse(r *fundraiser.PayResult, store storage.Storage) PayResponse {
	return PayResponse{
		PaymentResponse: NewPaymentResponse(&r.Payment, store),
		Change:          r.Change,
		PaidAmount:      r.PaidAmount,
		Status:          paymentStatus(r.PaidAmount, r.Fundraiser.AmountPerChild),
	}
}

type WithdrawResponse struct {
	PaymentResponse
	PaidAmount int64         `json:"paidAmount" example:"1000"`
	Status     PaymentStatus `json:"status" enums:"unpaid,partial,paid"`
}

func NewWithdrawResponse(withdrawal *fundraiser.WithdrawResult, store storage.Storage) WithdrawResponse {
	return WithdrawResponse{
		PaymentResponse: NewPaymentResponse(&withdrawal.Payment, store),
		PaidAmount:      withdrawal.PaidAmount,
		Status:          paymentStatus(withdrawal.PaidAmount, withdrawal.Fundraiser.AmountPerChild),
	}
}

type PayoutRequest struct {
	Amount int64  `json:"amount" binding:"required,gt=0" example:"3000"`
	Title  string `json:"title" binding:"required,max=140" example:"Deposit for the theatre"`
}

type PayoutResponse struct {
	ID        int64     `json:"id"`
	Amount    int64     `json:"amount" example:"3000"`
	Title     string    `json:"title" example:"Deposit for the theatre"`
	CreatedAt time.Time `json:"createdAt"`
}

func NewPayoutResponse(payout *model.FundraiserPayout) PayoutResponse {
	return PayoutResponse{
		ID:        payout.ID,
		Amount:    payout.Amount,
		Title:     payout.Transfer.Details,
		CreatedAt: payout.CreatedAt,
	}
}

type SurplusRefundPreviewResponse struct {
	Child      PersonResponse `json:"child"`
	PaidBy     PersonResponse `json:"paidBy"`
	PaidAmount int64          `json:"paidAmount" example:"4000"`
	Amount     int64          `json:"amount" example:"222"`
}

func NewSurplusRefundPreviewResponse(preview *fundraiser.SurplusRefundPreview, store storage.Storage) SurplusRefundPreviewResponse {
	return SurplusRefundPreviewResponse{
		Child:      newChildResponse(&preview.Child, store),
		PaidBy:     newUserResponse(&preview.PaidBy, store),
		PaidAmount: preview.PaidAmount,
		Amount:     preview.Amount,
	}
}

type SurplusRefundResponse struct {
	ID        int64          `json:"id"`
	Child     PersonResponse `json:"child"`
	PaidBy    PersonResponse `json:"paidBy"`
	Amount    int64          `json:"amount" example:"222"`
	CreatedAt time.Time      `json:"createdAt"`
}

func NewSurplusRefundResponse(refund *fundraiser.SurplusRefund, store storage.Storage) SurplusRefundResponse {
	return SurplusRefundResponse{
		ID:        refund.ID,
		Child:     newChildResponse(&refund.Child, store),
		PaidBy:    newUserResponse(&refund.PaidBy, store),
		Amount:    refund.Amount,
		CreatedAt: refund.CreatedAt,
	}
}
