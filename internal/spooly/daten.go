package spooly

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// Die Lesewege der Oberfläche über die API v1 von Spooly. Die Strukturen
// nehmen nur auf, was die Oberfläche braucht.

// Ich ist die Antwort von GET /api/v1/me.
type Ich struct {
	Account string `json:"account"`
	KeyName string `json:"key_name"`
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
}

// SlotSpule ist die Spule in einem Slot.
type SlotSpule struct {
	ID       string  `json:"id"`
	Number   *int    `json:"number"`
	Title    string  `json:"title"`
	Material *string `json:"material"`
	ColorHex *string `json:"color_hex"`
}

// Slot ist ein Platz eines Druckers. SlotID gibt es nur, wenn Spooly den
// Platz ändern lässt.
type Slot struct {
	Printer string     `json:"printer"`
	Slot    string     `json:"slot"`
	Spool   *SlotSpule `json:"spool"`
	SlotID  *string    `json:"slot_id"`
}

// DruckSpule ist ein Spulenanteil eines Drucks.
type DruckSpule struct {
	ID     *string `json:"id"`
	Number *int    `json:"number"`
	Title  string  `json:"title"`
	Grams  float64 `json:"grams"`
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

// Ich liest GET /api/v1/me.
func (c *Client) Ich(ctx context.Context) (Ich, error) {
	var a Ich
	err := c.do(ctx, http.MethodGet, "/api/v1/me", nil, &a)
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

// Slots liest die Belegung aller Drucker.
func (c *Client) Slots(ctx context.Context) ([]Slot, error) {
	var a struct {
		Items []Slot `json:"items"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/slots", nil, &a)
	return a.Items, err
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
