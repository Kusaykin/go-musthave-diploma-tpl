package handler

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/middleware"
	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

func (h *Handler) uploadOrder(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserID(r.Context())
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	if !hasContentType(r, contentTypeText) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	body, err := readBody(w, r)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	number := strings.TrimSpace(string(body))
	if number == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	err = h.orders.Upload(r.Context(), userID, number)

	switch {
	case err == nil:
		w.WriteHeader(http.StatusAccepted)
	case errors.Is(err, model.ErrOrderOwnedByUser):
		w.WriteHeader(http.StatusOK)
	case errors.Is(err, model.ErrOrderOwnedByAnother):
		w.WriteHeader(http.StatusConflict)
	case errors.Is(err, model.ErrInvalidOrderNumber):
		w.WriteHeader(http.StatusUnprocessableEntity)
	case errors.Is(err, model.ErrUserNotFound):
		w.WriteHeader(http.StatusUnauthorized)
	default:
		h.internalError(w, "upload order", err)
	}
}

func (h *Handler) listOrders(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserID(r.Context())
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	orders, err := h.orders.List(r.Context(), userID)
	if err != nil {
		h.internalError(w, "list orders", err)
		return
	}

	if len(orders) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	h.writeJSON(w, http.StatusOK, orders)
}
