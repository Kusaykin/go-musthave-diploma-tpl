package model

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseMoney(t *testing.T) {
	tests := []struct {
		in      string
		want    Money
		wantErr error
	}{
		{in: "0", want: 0},
		{in: "0.00", want: 0},
		{in: "-0", want: 0},
		{in: "-0.004", want: 0},
		{in: "751", want: 75100},
		{in: "0.01", want: 1},
		{in: "0.1", want: 10},
		{in: "500.5", want: 50050},
		{in: "500.50", want: 50050},
		{in: "729.98", want: 72998},
		{in: "007.5", want: 750},
		{in: "10.994", want: 1099},
		{in: "10.995", want: 1100},
		{in: "10.999", want: 1100},
		{in: "0.005", want: 1},
		{in: "0.0049999", want: 0},
		{in: "9999999999999.99", want: MaxMoney},
		{in: "9999999999999.994", want: MaxMoney},
		{in: "9999999999999.995", wantErr: ErrMoneyTooLarge},
		{in: "10000000000000", wantErr: ErrMoneyTooLarge},
		{in: "-10000000000000", wantErr: ErrMoneyTooLarge},
		{in: "92233720368547758", wantErr: ErrMoneyTooLarge},
		{in: "99999999999999999999999", wantErr: ErrMoneyTooLarge},
		{in: "-1", wantErr: ErrMoneyNegative},
		{in: "-0.01", wantErr: ErrMoneyNegative},
		{in: "-0.005", wantErr: ErrMoneyNegative},
		{in: "", wantErr: ErrMoneyFormat},
		{in: "abc", wantErr: ErrMoneyFormat},
		{in: `"751"`, wantErr: ErrMoneyFormat},
		{in: "null", wantErr: ErrMoneyFormat},
		{in: "1e2", wantErr: ErrMoneyFormat},
		{in: "1.", wantErr: ErrMoneyFormat},
		{in: ".5", wantErr: ErrMoneyFormat},
		{in: "+1", wantErr: ErrMoneyFormat},
		{in: " 1", wantErr: ErrMoneyFormat},
		{in: "1,5", wantErr: ErrMoneyFormat},
		{in: "NaN", wantErr: ErrMoneyFormat},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseMoney(tt.in)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Zero(t, got)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestMoneyFormat(t *testing.T) {
	tests := []struct {
		in       Money
		wantJSON string
		wantText string
	}{
		{0, "0", "0.00"},
		{1, "0.01", "0.01"},
		{10, "0.1", "0.10"},
		{4200, "42", "42.00"},
		{50050, "500.5", "500.50"},
		{72998, "729.98", "729.98"},
		{100005, "1000.05", "1000.05"},
		{-150, "-1.5", "-1.50"},
		{math.MaxInt64, "92233720368547758.07", "92233720368547758.07"},
		{math.MinInt64, "-92233720368547758.08", "-92233720368547758.08"},
	}

	for _, tt := range tests {
		t.Run(tt.wantText, func(t *testing.T) {
			got, err := json.Marshal(tt.in)

			require.NoError(t, err)
			assert.Equal(t, tt.wantJSON, string(got))
			assert.Equal(t, tt.wantText, tt.in.String())
		})
	}
}

func TestMoneyUnmarshalJSON(t *testing.T) {
	var got struct {
		Sum Money `json:"sum"`
	}

	require.NoError(t, json.Unmarshal([]byte(`{"sum": 751}`), &got))
	assert.Equal(t, Money(75100), got.Sum)

	require.NoError(t, json.Unmarshal([]byte(`{"sum": 100.55}`), &got))
	assert.Equal(t, Money(10055), got.Sum)

	for _, in := range []string{`{"sum": -1}`, `{"sum": "751"}`, `{"sum": null}`, `{"sum": 1e2}`, `{"sum": true}`} {
		t.Run(in, func(t *testing.T) {
			got.Sum = 7

			assert.Error(t, json.Unmarshal([]byte(in), &got))
			assert.Equal(t, Money(7), got.Sum, "значение не должно меняться при ошибке")
		})
	}
}

func TestMoneyRoundTrip(t *testing.T) {
	for _, in := range []string{"0", "42", "500.5", "729.98", "0.01", "1000.05"} {
		t.Run(in, func(t *testing.T) {
			var m Money
			require.NoError(t, json.Unmarshal([]byte(in), &m))

			out, err := json.Marshal(m)
			require.NoError(t, err)
			assert.Equal(t, in, string(out))

			back, err := ParseMoney(m.String())
			require.NoError(t, err)
			assert.Equal(t, m, back)
		})
	}
}

func TestMoneyArithmeticIsExact(t *testing.T) {
	var sum Money

	for range 10 {
		sum += 10
	}

	assert.Equal(t, Money(100), sum, "десять раз по 0.1 — ровно 1")
}
