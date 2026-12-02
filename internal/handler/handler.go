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

type Services struct {
	Users  UserService
	Orders OrderService
}

type Handler struct {
	log      *zap.Logger
	users    UserService
	orders   OrderService
	tokenTTL time.Duration
}

func New(log *zap.Logger, svc Services, tokenTTL time.Duration) *Handler {
	return &Handler{log: log, users: svc.Users, orders: svc.Orders, tokenTTL: tokenTTL}
}
