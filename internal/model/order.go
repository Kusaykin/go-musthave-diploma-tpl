package model

import (
	"encoding/json"
	"time"
)

type OrderStatus string

const (
	OrderNew        OrderStatus = "NEW"
	OrderProcessing OrderStatus = "PROCESSING"
	OrderInvalid    OrderStatus = "INVALID"
	OrderProcessed  OrderStatus = "PROCESSED"
)

// Final сообщает, что статус окончательный и больше не изменится.
func (s OrderStatus) Final() bool {
	return s == OrderInvalid || s == OrderProcessed
}

func (s OrderStatus) Valid() bool {
	switch s {
	case OrderNew, OrderProcessing, OrderInvalid, OrderProcessed:
		return true
	default:
		return false
	}
}

type Order struct {
	Number     string
	UserID     UserID
	Status     OrderStatus
	Accrual    *Money
	UploadedAt time.Time
}

func (o Order) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Number     string      `json:"number"`
		Status     OrderStatus `json:"status"`
		Accrual    *Money      `json:"accrual,omitempty"`
		UploadedAt string      `json:"uploaded_at"`
	}{
		Number:     o.Number,
		Status:     o.Status,
		Accrual:    o.Accrual,
		UploadedAt: o.UploadedAt.Format(time.RFC3339),
	})
}
