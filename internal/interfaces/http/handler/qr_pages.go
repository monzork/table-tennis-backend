package handler

import (
	"net/url"
	"strconv"
	"strings"

	"table-tennis-backend/internal/interfaces/http/i18n"
	"table-tennis-backend/internal/interfaces/http/web"
)

// qrTarget is what a QR code opens: a table's scoreboard while it has a table
// (so one printed code serves the table all day), else the match's own page.
type qrTarget struct {
	matchID, eventID, tournamentID string
	table                          int
}

func qrTargetOf(c *web.Ctx) qrTarget {
	n, _ := strconv.Atoi(c.Query("table"))
	return qrTarget{matchID: c.Query("matchId"), eventID: c.Query("eventId"), tournamentID: c.Query("tournamentId"), table: max(n, 0)}
}

// scoreURL is the address the code opens (the typed-scores form; "/live" after
// it is the point-by-point scoreboard), or "" if the target names nothing.
func (q qrTarget) scoreURL(base string) string {
	switch {
	case q.table > 0 && q.eventID != "":
		return base + "/score/e/" + q.eventID + "/table/" + strconv.Itoa(q.table)
	case q.table > 0 && q.tournamentID != "":
		return base + "/score/t/" + q.tournamentID + "/table/" + strconv.Itoa(q.table)
	case q.matchID != "":
		return base + "/score/" + q.matchID
	}
	return ""
}

// query is the target as query parameters, for the links that act on it.
func (q qrTarget) query() url.Values {
	v := url.Values{}
	for k, s := range map[string]string{"matchId": q.matchID, "eventId": q.eventID, "tournamentId": q.tournamentID} {
		if s != "" {
			v.Set(k, s)
		}
	}
	if q.table > 0 {
		v.Set("table", strconv.Itoa(q.table))
	}
	return v
}

// QRModal fills the dialog every QR button opens: the code, how to print it
// and a link to it. mode is "live" (point by point) or "manual" (type the sets).
// GET /admin/qr
func (h *MatchHandler) QRModal(c *web.Ctx) error {
	q := qrTargetOf(c)
	link := q.scoreURL(c.BaseURL())
	if link == "" {
		return web.NewError(web.StatusBadRequest, "Nothing to show a code for")
	}
	lang := getLang(c)
	T := i18n.PrecomputedMaps[lang]
	label := ""
	if q.matchID != "" {
		if m, err := h.matchRepo.GetByID(c.Context(), q.matchID); err == nil && m != nil {
			label = sideName(m.TeamA, "A") + " vs " + sideName(m.TeamB, "B")
		}
	}
	if q.table > 0 {
		table := i18n.T(lang, "board.table") + " " + strconv.Itoa(q.table)
		if label == "" {
			label = table
		} else {
			label += " (" + table + ")"
		}
	}
	mode := "live"
	if c.Query("mode") == "manual" {
		mode = "manual"
	}
	target := link
	if mode == "live" {
		target += "/live"
	}
	return c.Render("admin/partials/qr-modal-body", web.Map{
		"T":        T,
		"Label":    label,
		"Mode":     mode,
		"Link":     target,
		"Image":    "/qr?size=1000&data=" + url.QueryEscape(target),
		"LiveHref": "/admin/qr?" + withParam(q.query(), "mode", "live"),
		"TextHref": "/admin/qr?" + withParam(q.query(), "mode", "manual"),
		"Print":    "/admin/qr/print?" + q.query().Encode(),
	})
}

func withParam(v url.Values, k, s string) string {
	v.Set(k, s)
	return v.Encode()
}

type qrSheet struct {
	Table int
	Codes []qrCode
}

type qrCode struct{ Label, Image string }

// QRPrint is a sheet of codes that prints itself: one page per code set, then a
// page with the table's number to stick beside it. Without "type" it first asks
// which codes to print. The target is one match or table, or "tables" (a
// comma-separated list) of an event or tournament.
// GET /admin/qr/print
func (h *MatchHandler) QRPrint(c *web.Ctx) error {
	q := qrTargetOf(c)
	targets := []qrTarget{q}
	if list := c.Query("tables"); list != "" {
		targets = nil
		for _, s := range strings.Split(list, ",") {
			if n, err := strconv.Atoi(s); err == nil && n > 0 {
				t := q
				t.table, t.matchID = n, ""
				targets = append(targets, t)
			}
		}
	}
	kind := c.Query("type")
	if kind != "live" && kind != "manual" && kind != "both" {
		T := i18n.PrecomputedMaps[getLang(c)]
		v, _ := url.ParseQuery(string(c.Request().URI().QueryString()))
		choose := func(k string) string { v.Set("type", k); return "/admin/qr/print?" + v.Encode() }
		return c.Render("admin/qr-print", web.Map{"T": T, "Choose": true,
			"Live": choose("live"), "Manual": choose("manual"), "Both": choose("both")})
	}

	// Printed for the people at the tables, who read Spanish whatever language the admin uses.
	const printLang = "es"
	T := i18n.PrecomputedMaps[printLang]
	base := c.BaseURL()
	var sheets []qrSheet
	for _, t := range targets {
		link := t.scoreURL(base)
		if link == "" {
			continue
		}
		code := func(label, to string) qrCode {
			return qrCode{Label: label, Image: "/qr?size=1000&data=" + url.QueryEscape(to)}
		}
		s := qrSheet{Table: t.table}
		if kind != "manual" {
			s.Codes = append(s.Codes, code(i18n.T(printLang, "qr.live_label"), link+"/live"))
		}
		if kind != "live" {
			s.Codes = append(s.Codes, code(i18n.T(printLang, "qr.manual_label"), link))
		}
		sheets = append(sheets, s)
	}
	if len(sheets) == 0 {
		return web.NewError(web.StatusBadRequest, "No tables to print")
	}
	return c.Render("admin/qr-print", web.Map{"T": T, "Sheets": sheets, "Single": kind != "both"})
}
