package service

import (
	"context"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/luhn"
	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

const maxOrderNumberLen = 64

type OrderStore interface {
	AddOrder(ctx context.Context, userID model.UserID, number string) error
}

type Orders struct {
	store OrderStore
}

func NewOrders(store OrderStore) *Orders {
	return &Orders{store: store}
}

func (s *Orders) Upload(ctx context.Context, userID model.UserID, number string) error {
	if len(number) > maxOrderNumberLen || !luhn.Valid(number) {
		return model.ErrInvalidOrderNumber
	}

	err := s.store.AddOrder(ctx, userID, number)
	if err != nil {
		return wrapUnlessDomain("upload order", err,
			model.ErrOrderOwnedByUser, model.ErrOrderOwnedByAnother, model.ErrUserNotFound)
	}

	return nil
}
