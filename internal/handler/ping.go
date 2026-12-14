package handler

import (
	"net/http"
)

func (h *Handler) PingHandler(resp http.ResponseWriter, req *http.Request) {
	if h.db == nil {
		http.Error(resp, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	err := h.db.Ping(req.Context())
	if err != nil {
		http.Error(resp, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	resp.Header().Set("Content-Type", "text/plain; charset=utf-8")
	resp.WriteHeader(http.StatusOK)
}
