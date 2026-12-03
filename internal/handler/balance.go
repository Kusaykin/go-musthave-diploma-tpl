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

func (h *Handler) withdraw(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserID(r.Context())
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	var req model.WithdrawRequest

	if err := readJSON(w, r, &req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	err := h.balances.Withdraw(r.Context(), userID, req)

	switch {
	case err == nil:
		w.WriteHeader(http.StatusOK)
	case errors.Is(err, model.ErrWithdrawalFormat):
		w.WriteHeader(http.StatusBadRequest)
	case errors.Is(err, model.ErrUserNotFound):
		w.WriteHeader(http.StatusUnauthorized)
	case errors.Is(err, model.ErrInsufficientFunds):
		w.WriteHeader(http.StatusPaymentRequired)
	case errors.Is(err, model.ErrInvalidOrderNumber), errors.Is(err, model.ErrWithdrawalExists):
		w.WriteHeader(http.StatusUnprocessableEntity)
	default:
		h.internalError(w, "withdraw", err)
	}
}

func (h *Handler) listWithdrawals(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserID(r.Context())
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	withdrawals, err := h.balances.Withdrawals(r.Context(), userID)
	if err != nil {
		h.internalError(w, "list withdrawals", err)
		return
	}

	if len(withdrawals) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	h.writeJSON(w, http.StatusOK, withdrawals)
}
