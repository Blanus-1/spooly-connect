package api

import (
	"cmp"
	"context"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/blanus-1/spooly-connect/internal/spooly"
)

// Die Wege der Wellen 2 bis 4: neue Spule anlegen, die Dashboard-Karte und das
// Wartungsbuch.

// maxRest ist das größte Restgewicht, das die Oberfläche beim Anlegen annimmt.
const maxRest = 5000

var farbeForm = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// groesseFuer ist die Größe der vollen Spule zu einem Restgewicht: 1000 g, bei
// mehr Rest in 250-g-Schritten darüber.
func groesseFuer(rest float64) float64 {
	return math.Max(1000, math.Ceil(rest/250)*250)
}

// spuleNeu legt eine Spule in Spooly an und setzt sie, wenn ein Platz dabei
// ist, gleich dort ein. Klappt nur das Einsetzen nicht, bleibt die Spule
// trotzdem angelegt und die Antwort sagt es.
func (d *dienst) spuleNeu(ctx context.Context, m Modul, req anfrage) antwort {
	var b struct {
		SlotID    string  `json:"slot_id"`
		Name      string  `json:"name"`
		Material  string  `json:"material"`
		Color     string  `json:"color"`
		Remaining float64 `json:"remaining_g"`
	}
	if a := lies(req, &b); a != nil {
		return *a
	}
	b.Name, b.Material = strings.TrimSpace(b.Name), strings.TrimSpace(b.Material)
	if b.Material == "" || !farbeForm.MatchString(b.Color) || !(b.Remaining > 0 && b.Remaining <= maxRest) {
		return problem(http.StatusBadRequest, "bad_request", "Material, Farbe und Restgewicht fehlen oder passen nicht")
	}
	ae, err := m.SpuleAnlegen(ctx, spooly.NeueSpule{Name: b.Name, ColorHex: b.Color, Material: b.Material, SpoolSizeGrams: groesseFuer(b.Remaining), RemainingGrams: b.Remaining})
	d.vergessen()
	if err != nil {
		return fehler(err)
	}
	out := map[string]any{"change_id": ae.ChangeID, "assigned": false}
	if ae.Spool != nil {
		out["spool_id"], out["number"], out["title"] = ae.Spool.ID, ae.Spool.Number, ae.Spool.Title
		if b.SlotID != "" {
			// Die Farbe hat die Person selbst gewählt, also keine Rückfrage.
			if err := m.SlotZuordnen(ctx, b.SlotID, ae.Spool.ID, true); err != nil {
				out["assign_error"] = "assign_failed"
			} else {
				out["assigned"] = true
			}
			d.vergessen()
		}
	}
	return jsonAntwort(http.StatusOK, out)
}

type karteSpule struct {
	ID        string   `json:"id"`
	Number    *int     `json:"number"`
	Title     string   `json:"title"`
	Color     string   `json:"color,omitempty"`
	Finish    string   `json:"finish,omitempty"`
	Remaining *float64 `json:"remaining_g"`
	Full      *float64 `json:"full_g"`
	FillLevel string   `json:"fill_level"`
}

type karteMonat struct {
	Year     int      `json:"year"`
	Month    int      `json:"month"`
	Grams    float64  `json:"grams"`
	Cost     *float64 `json:"cost"`
	Currency string   `json:"currency"`
}

// anteil ist, wie voll die Spule noch ist, 1 wenn unbekannt.
func (s karteSpule) anteil() float64 {
	if s.Remaining == nil || s.Full == nil || *s.Full <= 0 {
		return 1
	}
	return *s.Remaining / *s.Full
}

// maxKarte ist, wie viele knappe Spulen die Karte namentlich zeigt.
const maxKarte = 3

// karte liefert der Dashboard-Karte die knappen Spulen, die leersten zuerst,
// und den Verbrauch des laufenden Monats.
func (d *dienst) karte(ctx context.Context, m Modul, _ anfrage) antwort {
	st := m.Status()
	leer := func(zustand string) antwort {
		return jsonAntwort(http.StatusOK, map[string]any{"spooly": zustand, "low": []karteSpule{}, "low_count": 0, "month": nil})
	}
	if st.State != "paired" {
		return leer(st.State)
	}
	liste, err := d.spulenListe(ctx, m)
	if err != nil {
		return leer(spoolyZustand(st, err))
	}
	knapp := []karteSpule{}
	for _, s := range liste {
		if f := deref(s.FillLevel); f == "low" || f == "crit" {
			knapp = append(knapp, karteSpule{ID: s.ID, Number: s.Number, Title: s.Title, Color: deref(s.ColorHex), Finish: deref(s.Finish), Remaining: s.RemainingGrams, Full: s.SpoolSizeGrams, FillLevel: f})
		}
	}
	slices.SortStableFunc(knapp, func(x, y karteSpule) int { return cmp.Compare(x.anteil(), y.anteil()) })
	anzahl := len(knapp)

	var monat *karteMonat
	jetzt := d.jetzt()
	stat, err := gemerkt(d, "statistik", func() (spooly.Statistik, error) { return m.Statistik(ctx, jetzt.Year(), int(jetzt.Month())) })
	if err == nil {
		monat = &karteMonat{Year: jetzt.Year(), Month: int(jetzt.Month()), Grams: stat.Grams, Currency: stat.Currency}
		if stat.FilamentCost > 0 {
			monat.Cost = &stat.FilamentCost
		}
	}
	return jsonAntwort(http.StatusOK, map[string]any{"spooly": "ok", "low": knapp[:min(anzahl, maxKarte)], "low_count": anzahl, "month": monat})
}

type wartungAufgabe struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Status    string  `json:"status"`
	Metric    string  `json:"metric"`
	Interval  float64 `json:"interval"`
	Remaining float64 `json:"remaining"`
}

type wartungDrucker struct {
	HasPlan        bool             `json:"has_plan"`
	Hours          float64          `json:"hours"`
	HoursConfirmed bool             `json:"hours_confirmed"`
	Tasks          []wartungAufgabe `json:"tasks"`
}

// rang ordnet die Aufgaben: überfällig zuerst, dann bald, dann der Rest.
var rang = map[string]int{"due": 0, "soon": 1, "ok": 2}

// pausiert sagt, ob eine Aufgabe in Spooly zurückgestellt ist.
func pausiert(t spooly.WartungAufgabe, jetzt time.Time) bool {
	if t.SnoozedUntil == nil {
		return false
	}
	bis, err := time.Parse(time.RFC3339, *t.SnoozedUntil)
	return err == nil && bis.After(jetzt)
}

// wartung liefert je Drucker (nach der ID in Connect) die offenen Aufgaben aus
// dem Wartungsbuch. Zugeordnet wird über die Drucker-ID, die Spooly bei den
// Plätzen nennt.
func (d *dienst) wartung(ctx context.Context, m Modul, _ anfrage) antwort {
	st := m.Status()
	leer := func(zustand string) antwort {
		return jsonAntwort(http.StatusOK, map[string]any{"spooly": zustand, "printers": map[string]wartungDrucker{}})
	}
	if st.State != "paired" {
		return leer(st.State)
	}
	w, err := gemerkt(d, "wartung", func() (spooly.Wartung, error) { return m.Wartung(ctx) })
	if err != nil {
		return leer(spoolyZustand(st, err))
	}
	jetzt := d.jetzt()
	out := map[string]wartungDrucker{}
	for _, g := range m.Geraete() {
		pl, err := d.plaetzeVon(ctx, m, g.Key)
		if err != nil || pl.PrinterID == "" {
			continue
		}
		a := wartungDrucker{Tasks: []wartungAufgabe{}}
		for _, p := range w.Printers {
			if p.PrinterID == pl.PrinterID {
				a.Hours, a.HoursConfirmed = p.Hours, p.HoursConfirmed
			}
		}
		for _, t := range w.Tasks {
			if t.PrinterID != pl.PrinterID {
				continue
			}
			a.HasPlan = true
			if !pausiert(t, jetzt) {
				a.Tasks = append(a.Tasks, wartungAufgabe{ID: t.ID, Name: t.Name, Status: t.Status, Metric: t.Metric, Interval: t.Interval, Remaining: t.Remaining})
			}
		}
		slices.SortStableFunc(a.Tasks, func(x, y wartungAufgabe) int {
			if c := cmp.Compare(rang[x.Status], rang[y.Status]); c != 0 {
				return c
			}
			return cmp.Compare(x.Remaining, y.Remaining)
		})
		out[g.ID] = a
	}
	return jsonAntwort(http.StatusOK, map[string]any{"spooly": "ok", "printers": out})
}

// erledigt hakt eine Aufgabe ab. Die Nummer der Änderung braucht die Person
// fürs Rückgängig.
func (d *dienst) erledigt(ctx context.Context, m Modul, req anfrage) antwort {
	var b struct {
		TaskID string `json:"task_id"`
	}
	if a := lies(req, &b); a != nil {
		return *a
	}
	if b.TaskID == "" {
		return problem(http.StatusBadRequest, "bad_request", "task_id fehlt")
	}
	ae, err := m.WartungErledigt(ctx, b.TaskID)
	d.vergessen()
	if err != nil {
		return fehler(err)
	}
	return jsonAntwort(http.StatusOK, map[string]int{"change_id": ae.ChangeID})
}

// rueckgaengig macht eine Änderung dieser Kopplung rückgängig.
func (d *dienst) rueckgaengig(ctx context.Context, m Modul, req anfrage) antwort {
	var b struct {
		ChangeID int `json:"change_id"`
	}
	if a := lies(req, &b); a != nil {
		return *a
	}
	if b.ChangeID <= 0 {
		return problem(http.StatusBadRequest, "bad_request", "change_id fehlt")
	}
	err := m.AenderungZurueck(ctx, b.ChangeID)
	d.vergessen()
	if err != nil {
		return fehler(err)
	}
	return jsonAntwort(http.StatusOK, map[string]bool{"ok": true})
}
