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

type Handler struct {
	log      *zap.Logger
	users    UserService
	tokenTTL time.Duration
}

func New(log *zap.Logger, users UserService, tokenTTL time.Duration) *Handler {
	return &Handler{log: log, users: users, tokenTTL: tokenTTL}
}
