package model

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOrderStatus(t *testing.T) {
	tests := []struct {
		status OrderStatus
		valid  bool
		final  bool
	}{
		{OrderNew, true, false},
		{OrderProcessing, true, false},
		{OrderInvalid, true, true},
		{OrderProcessed, true, true},
		{"REGISTERED", false, false},
		{"", false, false},
	}

	for _, tt := range tests {
		t.Run(string(tt.status), func(t *testing.T) {
			assert.Equal(t, tt.valid, tt.status.Valid())
			assert.Equal(t, tt.final, tt.status.Final())
		})
	}
}

func TestOrderJSON(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	accrual := Money(50000)

	orders := []Order{
		{
			Number:     "9278923470",
			UserID:     "user-id",
			Status:     OrderProcessed,
			Accrual:    &accrual,
			UploadedAt: time.Date(2020, 12, 10, 15, 15, 45, 123456789, msk),
		},
		{
			Number:     "12345678903",
			UserID:     "user-id",
			Status:     OrderProcessing,
			UploadedAt: time.Date(2020, 12, 10, 15, 12, 1, 0, msk),
		},
	}

	got, err := json.Marshal(orders)
	require.NoError(t, err)

	assert.JSONEq(t, `[
		{"number": "9278923470", "status": "PROCESSED", "accrual": 500, "uploaded_at": "2020-12-10T15:15:45+03:00"},
		{"number": "12345678903", "status": "PROCESSING", "uploaded_at": "2020-12-10T15:12:01+03:00"}
	]`, string(got))
	assert.NotContains(t, string(got), "user-id")
}

func TestOrderJSONZeroAccrualIsKept(t *testing.T) {
	zero := Money(0)

	got, err := json.Marshal(Order{Number: "1", Status: OrderProcessed, Accrual: &zero})

	require.NoError(t, err)
	assert.Contains(t, string(got), `"accrual":0`)
}

func TestOrderJSONFractionalAccrual(t *testing.T) {
	accrual := Money(72998)

	got, err := json.Marshal(Order{Number: "1", Status: OrderProcessed, Accrual: &accrual})

	require.NoError(t, err)
	assert.Contains(t, string(got), `"accrual":729.98`)
}
