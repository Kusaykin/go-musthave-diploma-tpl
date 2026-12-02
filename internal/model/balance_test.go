package model

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBalanceJSON(t *testing.T) {
	got, err := json.Marshal(Balance{Current: 50050, Withdrawn: 4200})

	require.NoError(t, err)
	assert.Equal(t, `{"current":500.5,"withdrawn":42}`, string(got))
}

func TestBalanceJSONZero(t *testing.T) {
	got, err := json.Marshal(Balance{})

	require.NoError(t, err)
	assert.Equal(t, `{"current":0,"withdrawn":0}`, string(got))
}

func TestWithdrawalJSON(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)

	got, err := json.Marshal([]Withdrawal{{
		Order:       "2377225624",
		Sum:         50000,
		ProcessedAt: time.Date(2020, 12, 9, 16, 9, 57, 999, msk),
	}})

	require.NoError(t, err)
	assert.JSONEq(t,
		`[{"order": "2377225624", "sum": 500, "processed_at": "2020-12-09T16:09:57+03:00"}]`, string(got))
}

func TestWithdrawRequestJSON(t *testing.T) {
	var req WithdrawRequest

	require.NoError(t, json.Unmarshal([]byte(`{"order": "2377225624", "sum": 751}`), &req))
	assert.Equal(t, WithdrawRequest{Order: "2377225624", Sum: 75100}, req)
}

func TestCredentialsJSON(t *testing.T) {
	var c Credentials

	require.NoError(t, json.Unmarshal([]byte(`{"login": "alice", "password": "secret"}`), &c))
	assert.Equal(t, Credentials{Login: "alice", Password: "secret"}, c)
}
