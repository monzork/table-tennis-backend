package handler

import (
	"strconv"
	"strings"
	"table-tennis-backend/internal/domain/qrcode"
	"table-tennis-backend/internal/interfaces/http/web"
)

// maxQRDataLen caps the text encoded into a QR code.
const maxQRDataLen = 512

type QRHandler struct {
	generator qrcode.Generator
}

func NewQRHandler(generator qrcode.Generator) *QRHandler {
	return &QRHandler{generator: generator}
}

func (h *QRHandler) Generate(c *web.Ctx) error {
	data := c.Query("data")
	if data == "" {
		return c.Status(web.StatusBadRequest).SendString("data parameter is required")
	}

	if len(data) > maxQRDataLen {
		return c.Status(web.StatusBadRequest).SendString("data is too long")
	}

	sizeStr := c.Query("size", "250")
	size, err := strconv.Atoi(sizeStr)
	if err != nil || size <= 0 || size > 1024 {
		size = 250 // default to 250 if invalid
	}

	pngBytes, err := h.generator.Generate(data, size)
	if err != nil {
		return c.Status(web.StatusInternalServerError).SendString("failed to generate QR code")
	}

	c.Set("Content-Type", "image/png")
	// Only a link back to this site is worth a long public cache; arbitrary
	// data gets a short one so the route is not a free CDN.
	if strings.HasPrefix(data, c.BaseURL()+"/") {
		c.Set("Cache-Control", "public, max-age=31536000")
	} else {
		c.Set("Cache-Control", "public, max-age=300")
	}
	return c.Send(pngBytes)
}
