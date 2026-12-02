package handler

import (
	"errors"
	"net/http"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/middleware"
	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

func (h *Handler) getBalance(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserID(r.Context())
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	balance, err := h.balances.Get(r.Context(), userID)

	switch {
	case err == nil:
		h.writeJSON(w, http.StatusOK, balance)
	case errors.Is(err, model.ErrUserNotFound):
		w.WriteHeader(http.StatusUnauthorized)
	default:
		h.internalError(w, "get balance", err)
	}
}
