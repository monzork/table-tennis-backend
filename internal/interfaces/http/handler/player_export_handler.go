package handler

import (
	"fmt"
	"table-tennis-backend/internal/interfaces/http/web"
	"time"

	"table-tennis-backend/internal/application/player"
)

// WithExportPlayersUseCase wires the player list download.
func (h *PlayerHandler) WithExportPlayersUseCase(uc *player.ExportPlayersUseCase) *PlayerHandler {
	h.exportPlayersUC = uc
	return h
}

// ExportExcel downloads every player with their ratings.
func (h *PlayerHandler) ExportExcel(c *web.Ctx) error {
	data, err := h.exportPlayersUC.Execute(c.Context())
	if err != nil {
		return ErrorHandler(err)
	}
	c.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="players-%s.xlsx"`, time.Now().Format("2006-01-02")))
	return c.Send(data)
}
