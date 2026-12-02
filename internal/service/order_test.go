package service

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

type addCall struct {
	userID model.UserID
	number string
}

type fakeOrderStore struct {
	err   error
	calls []addCall
}

func (f *fakeOrderStore) AddOrder(_ context.Context, userID model.UserID, number string) error {
	f.calls = append(f.calls, addCall{userID, number})

	return f.err
}

func TestUpload(t *testing.T) {
	store := &fakeOrderStore{}

	err := NewOrders(store).Upload(t.Context(), aliceID, "12345678903")

	require.NoError(t, err)
	assert.Equal(t, []addCall{{aliceID, "12345678903"}}, store.calls)
}

func TestUploadKeepsLeadingZeros(t *testing.T) {
	store := &fakeOrderStore{}
	orders := NewOrders(store)

	require.NoError(t, orders.Upload(t.Context(), aliceID, "12345678903"))
	require.NoError(t, orders.Upload(t.Context(), aliceID, "012345678903"))
	require.NoError(t, orders.Upload(t.Context(), aliceID, "0000"))

	assert.Equal(t, []addCall{
		{aliceID, "12345678903"},
		{aliceID, "012345678903"},
		{aliceID, "0000"},
	}, store.calls, "номер уходит в хранилище без изменений")
}

func TestUploadInvalidNumber(t *testing.T) {
	longValid := strings.Repeat("0", maxOrderNumberLen+1)

	tests := []struct {
		name   string
		number string
	}{
		{"пустой", ""},
		{"неверная контрольная цифра", "12345678904"},
		{"буквы", "1234567890a"},
		{"пробел внутри", "1234 5678903"},
		{"знак", "-12345678903"},
		{"длиннее предела", longValid},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeOrderStore{}

			err := NewOrders(store).Upload(t.Context(), aliceID, tt.number)

			require.ErrorIs(t, err, model.ErrInvalidOrderNumber)
			assert.Empty(t, store.calls, "невалидный номер не доходит до хранилища")
		})
	}
}

func TestUploadNumberAtLengthLimit(t *testing.T) {
	store := &fakeOrderStore{}

	err := NewOrders(store).Upload(t.Context(), aliceID, strings.Repeat("0", maxOrderNumberLen))

	require.NoError(t, err)
	assert.Len(t, store.calls, 1)
}

func TestUploadStoreErrors(t *testing.T) {
	for _, domain := range []error{model.ErrOrderOwnedByUser, model.ErrOrderOwnedByAnother, model.ErrUserNotFound} {
		t.Run(domain.Error(), func(t *testing.T) {
			err := NewOrders(&fakeOrderStore{err: domain}).Upload(t.Context(), aliceID, "12345678903")

			assert.Equal(t, domain, err, "доменная ошибка возвращается как есть")
		})
	}

	t.Run("внутренняя ошибка", func(t *testing.T) {
		err := NewOrders(&fakeOrderStore{err: errBoom}).Upload(t.Context(), aliceID, "12345678903")

		require.ErrorIs(t, err, errBoom)
		assert.ErrorContains(t, err, "upload order")
	})
}
