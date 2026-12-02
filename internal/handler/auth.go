package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/middleware"
	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

type authFunc func(ctx context.Context, cred model.Credentials) (string, error)

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	h.authenticate(w, r, "register", h.users.Register)
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	h.authenticate(w, r, "login", h.users.Login)
}

func (h *Handler) authenticate(w http.ResponseWriter, r *http.Request, op string, do authFunc) {
	var cred model.Credentials

	if err := readJSON(w, r, &cred); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	token, err := do(r.Context(), cred)

	switch {
	case err == nil:
		h.setAuth(w, token)
		w.WriteHeader(http.StatusOK)
	case errors.Is(err, model.ErrCredentialsFormat):
		w.WriteHeader(http.StatusBadRequest)
	case errors.Is(err, model.ErrLoginTaken):
		w.WriteHeader(http.StatusConflict)
	case errors.Is(err, model.ErrInvalidCredentials):
		w.WriteHeader(http.StatusUnauthorized)
	default:
		h.internalError(w, op, err)
	}
}

func (h *Handler) setAuth(w http.ResponseWriter, token string) {
	w.Header().Set("Authorization", "Bearer "+token)

	http.SetCookie(w, &http.Cookie{
		Name:     middleware.AuthCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(h.tokenTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}
