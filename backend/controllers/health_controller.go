package controllers

import (
	"net/http"
	"time"

	"sabuyhor/backend/helpers"
)

type HealthController struct {
	Service string
	Version string
}

func NewHealthController(service, version string) *HealthController {
	return &HealthController{Service: service, Version: version}
}

func (h *HealthController) Health(w http.ResponseWriter, _ *http.Request) {
	helpers.WriteJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"service": h.Service,
		"version": h.Version,
		"time":    time.Now().UTC(),
	})
}

func (h *HealthController) Hello(w http.ResponseWriter, _ *http.Request) {
	helpers.WriteJSON(w, http.StatusOK, map[string]string{
		"message": "สวัสดีจากแบ็กเอนด์ Go",
	})
}
