package httpapi

import (
	"net/http"
	"time"

	resourcesvc "github.com/11DingKing/crossreach-deployment-core/internal/resources"
)

func (s *Server) addInventory(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Region string `json:"region"`
		SKU    string `json:"sku"`
		Total  int    `json:"total_quantity"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	item, err := s.resources.AddInventory(r.Context(), principal(r.Context()), input.Region, input.SKU, input.Total)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"inventory_item": item})
}

func (s *Server) reserveResource(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ProjectID        string `json:"project_id"`
		InventoryItemID  string `json:"inventory_item_id"`
		Quantity         int    `json:"quantity"`
		InventoryVersion int64  `json:"inventory_version"`
		HoldMinutes      int    `json:"hold_minutes"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	reservation, err := s.resources.Reserve(r.Context(), principal(r.Context()), resourcesvc.ReserveInput{
		ProjectID: input.ProjectID, InventoryItemID: input.InventoryItemID, Quantity: input.Quantity,
		InventoryVersion: input.InventoryVersion, HoldFor: time.Duration(input.HoldMinutes) * time.Minute,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"reservation": reservation})
}

func (s *Server) assignEngineer(w http.ResponseWriter, r *http.Request) {
	var input resourcesvc.AssignmentInput
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	assignment, err := s.resources.AssignEngineer(r.Context(), principal(r.Context()), input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"engineer_assignment": assignment})
}
