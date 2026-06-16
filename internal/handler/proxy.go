package handler

import (
	"encoding/json"
	"net/http"

	"proxy-manager/internal/model"
	"proxy-manager/internal/service"
)

type ProxyHandler struct {
	svc service.ProxyService
}

func NewProxyHandler(svc service.ProxyService) *ProxyHandler {
	return &ProxyHandler{svc: svc}
}

func (h *ProxyHandler) Lease(w http.ResponseWriter, r *http.Request) {
	var req model.LeaseRequest
	// Optional filters, so body might be empty or invalid, ignore decode errors if body is empty
	if r.Body != nil {
		defer r.Body.Close()
		_ = json.NewDecoder(r.Body).Decode(&req)
	}

	resp, err := h.svc.Lease(r.Context(), &req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if !resp.Success {
		w.Header().Set("Content-Type", "application/json")
		// Status can be 404/503 per PRD, using 404 here
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(resp)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (h *ProxyHandler) Release(w http.ResponseWriter, r *http.Request) {
	var req model.ReleaseRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	if err := h.svc.Release(r.Context(), &req); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func (h *ProxyHandler) Stats(w http.ResponseWriter, r *http.Request) {
	total, inUse, free, err := h.svc.GetStats(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"total":  total,
		"in_use": inUse,
		"free":   free,
	})
}
