package handler

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/DBoyev/go-musthave-diploma-tpl/internal/middleware"
)

func NewRouter(h *Handler) http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.Logging(h.log))
	r.Use(middleware.Recover(h.log))
	r.Use(middleware.Gzip)

	r.Route("/api/user", func(r chi.Router) {
		r.Post("/register", h.notImplemented)
		r.Post("/login", h.notImplemented)

		r.Group(func(r chi.Router) {
			r.Post("/orders", h.notImplemented)
			r.Get("/orders", h.notImplemented)
			r.Get("/balance", h.notImplemented)
			r.Post("/balance/withdraw", h.notImplemented)
			r.Get("/withdrawals", h.notImplemented)
		})
	})

	return r
}

func (h *Handler) notImplemented(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNotImplemented)
}
