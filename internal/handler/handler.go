package handler

import (
	"context"
	"time"

	"go.uber.org/zap"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

type UserService interface {
	Register(ctx context.Context, cred model.Credentials) (string, error)
	Login(ctx context.Context, cred model.Credentials) (string, error)
}

type OrderService interface {
	Upload(ctx context.Context, userID model.UserID, number string) error
	List(ctx context.Context, userID model.UserID) ([]model.Order, error)
}

type BalanceService interface {
	Get(ctx context.Context, userID model.UserID) (model.Balance, error)
	Withdraw(ctx context.Context, userID model.UserID, req model.WithdrawRequest) error
	Withdrawals(ctx context.Context, userID model.UserID) ([]model.Withdrawal, error)
}

type Services struct {
	Users    UserService
	Orders   OrderService
	Balances BalanceService
}

type Handler struct {
	log      *zap.Logger
	users    UserService
	orders   OrderService
	balances BalanceService
	tokenTTL time.Duration
}

func New(log *zap.Logger, svc Services, tokenTTL time.Duration) *Handler {
	return &Handler{log: log, users: svc.Users, orders: svc.Orders, balances: svc.Balances, tokenTTL: tokenTTL}
}
