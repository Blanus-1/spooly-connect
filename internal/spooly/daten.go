package spooly

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Die Lesewege der Oberfläche über die API v1 von Spooly. Die Strukturen
// nehmen nur auf, was die Oberfläche braucht.

// Konto ist die Antwort von GET /api/v1/lan/prusa-connect/konto (Vertrag 6c).
type Konto struct {
	EmailHint string `json:"email_hint"`
	Plan      string `json:"plan"`
}

// Spule ist eine Spule aus GET /api/v1/spools.
type Spule struct {
	ID             string   `json:"id"`
	Number         *int     `json:"number"`
	Title          string   `json:"title"`
	Manufacturer   *string  `json:"manufacturer"`
	Material       *string  `json:"material"`
	Finish         *string  `json:"finish"`
	ColorHex       *string  `json:"color_hex"`
	ColorName      *string  `json:"color_name"`
	RemainingGrams *float64 `json:"remaining_grams"`
	SpoolSizeGrams *float64 `json:"spool_size_grams"`
	Location       *string  `json:"location"`
	FillLevel      *string  `json:"fill_level"`
	LabelPrinted   bool     `json:"label_printed"`
}

// PlatzSpule ist die Spule auf einem Platz (Vertrag 6a).
type PlatzSpule struct {
	ID             string   `json:"id"`
	Number         *int     `json:"number"`
	Title          string   `json:"title"`
	Material       *string  `json:"material"`
	ColorHex       *string  `json:"color_hex"`
	RemainingGrams *float64 `json:"remaining_grams"`
	FillLevel      *string  `json:"fill_level"`
}

// Platz ist ein Platz eines Druckers. SlotID gehört zu PUT und DELETE auf
// /api/v1/slots/{slot_id}.
type Platz struct {
	Platz   int         `json:"platz"`
	SlotID  string      `json:"slot_id"`
	Zustand string      `json:"zustand"`
	Spool   *PlatzSpule `json:"spool"`
	Quelle  *string     `json:"quelle"`
}

// Plaetze sind die Plätze eines Druckers. Ohne Autopilot bleibt die Liste
// leer und die Oberfläche zeigt nur.
type Plaetze struct {
	PrinterID string  `json:"printer_id"`
	Autopilot bool    `json:"autopilot"`
	Slots     []Platz `json:"slots"`
}

// JobDruck ist der Druck in Spooly zu einem Auftrag aus Connect (Vertrag 6b).
type JobDruck struct {
	JobID    string       `json:"job_id"`
	PrintID  string       `json:"print_id"`
	Status   string       `json:"status"`
	Grams    float64      `json:"grams"`
	Gemessen bool         `json:"gemessen"`
	Offen    bool         `json:"offen"`
	Spools   []DruckSpule `json:"spools"`
	Cost     *float64     `json:"cost"`
	Currency string       `json:"currency"`
}

// DruckSpule ist ein Spulenanteil eines Drucks.
type DruckSpule struct {
	ID     *string  `json:"id"`
	Number *int     `json:"number"`
	Title  string   `json:"title"`
	Grams  float64  `json:"grams"`
	Cost   *float64 `json:"cost"`
}

// Druck ist ein Druck aus GET /api/v1/prints.
type Druck struct {
	ID         string       `json:"id"`
	Name       *string      `json:"name"`
	Status     string       `json:"status"`
	StartedAt  *string      `json:"started_at"`
	FinishedAt *string      `json:"finished_at"`
	Printer    *string      `json:"printer"`
	Spools     []DruckSpule `json:"spools"`
}

const seite = 100

// maxSeiten begrenzt, wie viele Seiten wir nachladen (2000 Spulen).
const maxSeiten = 20

// Konto liest das Konto für die Einstellungsseite.
func (c *Client) Konto(ctx context.Context) (Konto, error) {
	var a Konto
	err := c.do(ctx, http.MethodGet, "/api/v1/lan/prusa-connect/konto", nil, &a)
	return a, err
}

// Spulen liest alle Spulen, die nicht archiviert sind.
func (c *Client) Spulen(ctx context.Context) ([]Spule, error) {
	var alle []Spule
	for i := range maxSeiten {
		var s struct {
			Items []Spule `json:"items"`
			Total int     `json:"total"`
		}
		pfad := "/api/v1/spools?limit=" + strconv.Itoa(seite) + "&offset=" + strconv.Itoa(i*seite)
		if err := c.do(ctx, http.MethodGet, pfad, nil, &s); err != nil {
			return nil, err
		}
		alle = append(alle, s.Items...)
		if len(s.Items) < seite || len(alle) >= s.Total {
			break
		}
	}
	return alle, nil
}

func druckerPfad(key, was string) string {
	return "/api/v1/lan/prusa-connect/printers/" + url.PathEscape(key) + "/" + was
}

// Plaetze liest die Plätze eines Druckers.
func (c *Client) Plaetze(ctx context.Context, key string) (Plaetze, error) {
	var a Plaetze
	err := c.do(ctx, http.MethodGet, druckerPfad(key, "slots"), nil, &a)
	return a, err
}

// Auftraege fragt, welche der Aufträge aus Connect Spooly als Druck kennt.
// Unbekannte fehlen in der Antwort.
func (c *Client) Auftraege(ctx context.Context, key string, ids []string) ([]JobDruck, error) {
	var a struct {
		Prints []JobDruck `json:"prints"`
	}
	err := c.do(ctx, http.MethodGet, druckerPfad(key, "prints")+"?ids="+url.QueryEscape(strings.Join(ids, ",")), nil, &a)
	return a.Prints, err
}

// Drucke liest die letzten Drucke, neueste zuerst.
func (c *Client) Drucke(ctx context.Context, anzahl int) ([]Druck, error) {
	var a struct {
		Items []Druck `json:"items"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/prints?limit="+strconv.Itoa(anzahl), nil, &a)
	return a.Items, err
}

// SlotZuordnen legt eine Spule in einen Slot. farbeOK bestätigt, dass die
// Farbe nicht zur Meldung des Druckers passt.
func (c *Client) SlotZuordnen(ctx context.Context, slotID, spuleID string, farbeOK bool) error {
	body := map[string]any{"spool_id": spuleID, "confirm_color": farbeOK}
	return c.do(ctx, http.MethodPut, "/api/v1/slots/"+url.PathEscape(slotID), body, nil)
}

// SlotLeeren nimmt die Spule aus dem Slot. Sie bleibt in Spooly.
func (c *Client) SlotLeeren(ctx context.Context, slotID string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/slots/"+url.PathEscape(slotID), nil, nil)
}

// UebernahmeAnfrage ist der Körper von POST /api/v1/import/prusa-materials
// (Vertrag Abschnitt 4). Die Spulen reichen wir so durch, wie die Oberfläche
// sie liest.
type UebernahmeAnfrage struct {
	DryRun      bool `json:"dry_run"`
	NurWasPasst bool `json:"nur_was_passt"`
	Spools      any  `json:"spools"`
}

// UebernahmeAntwort ist die Antwort darauf.
type UebernahmeAntwort struct {
	Gefunden   int               `json:"gefunden"`
	Neu        int               `json:"neu"`
	SchonDa    int               `json:"schon_da"`
	Passen     int               `json:"passen"`
	Limit      *int              `json:"limit"`
	Pro        bool              `json:"pro"`
	Angelegt   int               `json:"angelegt"`
	Zugeordnet int               `json:"zugeordnet"`
	Spulen     []UebernahmeZeile `json:"spulen"`
}

// UebernahmeZeile sagt, was mit einer Spule aus Materials geschieht oder
// geschah.
type UebernahmeZeile struct {
	MaterialsID string  `json:"materials_id"`
	Status      string  `json:"status"`
	SpoolID     *string `json:"spool_id"`
}

// Uebernehmen ruft die Übernahme aus Materials auf.
func (c *Client) Uebernehmen(ctx context.Context, a UebernahmeAnfrage) (UebernahmeAntwort, error) {
	var r UebernahmeAntwort
	err := c.do(ctx, http.MethodPost, "/api/v1/import/prusa-materials", a, &r)
	return r, err
}

// NeueSpule ist der Körper von POST /api/v1/spools (Vertrag 7g): eine Spule
// ohne NFC, Farbe aus den Farbfeldern.
type NeueSpule struct {
	Name           string  `json:"name,omitempty"`
	ColorHex       string  `json:"color_hex"`
	ColorName      string  `json:"color_name,omitempty"`
	Material       string  `json:"material"`
	SpoolSizeGrams float64 `json:"spool_size_grams"`
	RemainingGrams float64 `json:"remaining_grams"`
}

// Aenderung ist die Antwort jeder ändernden Anfrage der API v1. Die Nummer
// gehört zur Änderungsliste der Kopplung und zu 7e.
type Aenderung struct {
	ChangeID int         `json:"change_id"`
	Summary  string      `json:"summary"`
	Spool    *PlatzSpule `json:"spool"`
}

// Statistik ist, was die Karte vom Monat braucht (GET /api/v1/statistics).
type Statistik struct {
	Currency     string  `json:"currency"`
	Grams        float64 `json:"grams"`
	FilamentCost float64 `json:"filament_cost"`
}

// WartungAufgabe ist eine Aufgabe aus dem Wartungsbuch. Status ist due, soon
// oder ok, Remaining wird im Maß von Metric gezählt und ist bei überfälligen
// Aufgaben negativ.
type WartungAufgabe struct {
	ID           string  `json:"id"`
	PrinterID    string  `json:"printer_id"`
	Name         string  `json:"name"`
	Status       string  `json:"status"`
	Metric       string  `json:"metric"`
	Interval     float64 `json:"interval"`
	Remaining    float64 `json:"remaining"`
	SnoozedUntil *string `json:"snoozed_until"`
}

// WartungDrucker ist der Stand eines Druckers im Wartungsbuch.
type WartungDrucker struct {
	PrinterID      string  `json:"printer_id"`
	Hours          float64 `json:"hours"`
	HoursConfirmed bool    `json:"hours_confirmed"`
}

// Wartung ist die Antwort von GET /api/v1/maintenance.
type Wartung struct {
	Printers []WartungDrucker `json:"printers"`
	Tasks    []WartungAufgabe `json:"tasks"`
}

// SpuleAnlegen legt eine Spule an. Über das Gratis-Limit hinaus antwortet
// Spooly mit 403 FILAMENT_LIMIT_REACHED.
func (c *Client) SpuleAnlegen(ctx context.Context, n NeueSpule) (Aenderung, error) {
	var a Aenderung
	err := c.do(ctx, http.MethodPost, "/api/v1/spools", n, &a)
	return a, err
}

// Statistik liest die Zahlen eines Monats.
func (c *Client) Statistik(ctx context.Context, jahr, monat int) (Statistik, error) {
	var s Statistik
	err := c.do(ctx, http.MethodGet, "/api/v1/statistics?year="+strconv.Itoa(jahr)+"&month="+strconv.Itoa(monat), nil, &s)
	return s, err
}

// Wartung liest das Wartungsbuch.
func (c *Client) Wartung(ctx context.Context) (Wartung, error) {
	var w Wartung
	err := c.do(ctx, http.MethodGet, "/api/v1/maintenance", nil, &w)
	return w, err
}

// WartungErledigt hakt eine Aufgabe mit ihrer Standardaktion ab.
func (c *Client) WartungErledigt(ctx context.Context, aufgabe string) (Aenderung, error) {
	var a Aenderung
	err := c.do(ctx, http.MethodPost, "/api/v1/maintenance/tasks/"+url.PathEscape(aufgabe)+"/complete", struct{}{}, &a)
	return a, err
}

// AenderungZurueck macht eine Änderung rückgängig, die dieser Schlüssel
// gemacht hat (Vertrag 7e).
func (c *Client) AenderungZurueck(ctx context.Context, id int) error {
	return c.do(ctx, http.MethodPost, "/api/v1/lan/prusa-connect/changes/"+strconv.Itoa(id)+"/undo", struct{}{}, nil)
}
