package model

import (
	"encoding/json"
	"time"
)

type Balance struct {
	Current   Money `json:"current"`
	Withdrawn Money `json:"withdrawn"`
}

type Withdrawal struct {
	Order       string
	Sum         Money
	ProcessedAt time.Time
}

func (w Withdrawal) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Order       string `json:"order"`
		Sum         Money  `json:"sum"`
		ProcessedAt string `json:"processed_at"`
	}{
		Order:       w.Order,
		Sum:         w.Sum,
		ProcessedAt: w.ProcessedAt.Format(time.RFC3339),
	})
}

// WithdrawRequest — тело запроса на списание баллов.
type WithdrawRequest struct {
	Order string `json:"order"`
	Sum   Money  `json:"sum"`
}
