package web

import "net/http"

// Status codes, header names and media types the handlers use, so they need
// not import net/http only for a name.
const (
	StatusOK                   = http.StatusOK
	StatusNoContent            = http.StatusNoContent
	StatusFound                = http.StatusFound
	StatusBadRequest           = http.StatusBadRequest
	StatusUpgradeRequired      = http.StatusUpgradeRequired
	StatusUnauthorized         = http.StatusUnauthorized
	StatusForbidden            = http.StatusForbidden
	StatusNotFound             = http.StatusNotFound
	StatusConflict             = http.StatusConflict
	StatusUnsupportedMediaType = http.StatusUnsupportedMediaType
	StatusUnprocessableEntity  = http.StatusUnprocessableEntity
	StatusTooManyRequests      = http.StatusTooManyRequests
	StatusInternalServerError  = http.StatusInternalServerError
	StatusBadGateway           = http.StatusBadGateway
	StatusServiceUnavailable   = http.StatusServiceUnavailable

	HeaderXForwardedFor       = "X-Forwarded-For"
	HeaderContentType         = "Content-Type"
	HeaderCacheControl        = "Cache-Control"
	HeaderXContentTypeOptions = "X-Content-Type-Options"

	MIMEApplicationJSON     = "application/json"
	MIMEApplicationForm     = "application/x-www-form-urlencoded"
	MIMETextHTMLCharsetUTF8 = "text/html; charset=utf-8"
)
