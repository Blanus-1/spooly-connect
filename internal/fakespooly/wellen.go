package fakespooly

import (
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Die Wege der Wellen 2 bis 4 (Vertrag 7a bis 7e): Füllstand, Kosten,
// Etikett-Stand, neue Spulen, Statistik und Wartungsbuch.

const waehrung = "EUR"

// kontoZustand ist der Plan des Testkontos. Mit Plan free und einem Limit
// antwortet das Anlegen einer Spule ab dem Limit mit 403.
type kontoZustand struct {
	Plan  string `json:"plan"`
	Limit int    `json:"limit"`
}

// aufgabe ist eine Wartungsaufgabe eines Druckers, Rest in Druckstunden.
type aufgabe struct {
	ID, PrinterID, Name string

	Interval, Rest float64
}

// wartungsAenderung merkt, wie eine Aufgabe vor dem Erledigen stand.
type wartungsAenderung struct {
	Aufgabe    *aufgabe
	VorherRest float64
	Zurueck    bool
}

func zeiger[T any](v T) *T { return &v }

func startSpulen() []spule {
	return []spule{
		{ID: "sp_48", Number: 48, Title: "Prusament PLA Galaxy Black", Hersteller: "Prusament", Material: "PLA", Farbe: "#2B2B2B", Farbname: "Galaxy Black", Rest: 612.5, Groesse: 1000, Ort: "Regal oben", LabelPrinted: true, Preis: zeiger(42.9)},
		{ID: "sp_51", Number: 51, Title: "Prusament PETG Orange", Hersteller: "Prusament", Material: "PETG", Farbe: "#FF8000", Farbname: "Orange", Rest: 842, Groesse: 1000, Ort: "Regal oben", Preis: zeiger(29.99)},
		{ID: "sp_60", Number: 60, Title: "Fiberlogy Easy PLA Pastel Mint Vanilla Edition matt, Spule 2 von 3 aus dem Adventkalender", Hersteller: "Fiberlogy", Material: "PLA", Farbe: "#BFE8D3", Farbname: "Pastel Mint", Rest: 58, Groesse: 850, Ort: "Regal unten", Preis: zeiger(34.0)},
		{ID: "sp_61", Number: 61, Title: "Prusament PLA Lipstick Red", Hersteller: "Prusament", Material: "PLA", Farbe: "#C0172F", Farbname: "Lipstick Red", Rest: 180, Groesse: 1000, Ort: "Regal unten"},
		{ID: "sp_62", Number: 62, Title: "Prusament PETG Urban Grey", Hersteller: "Prusament", Material: "PETG", Farbe: "#7C7F86", Farbname: "Urban Grey", Rest: 1000, Groesse: 1000, LabelPrinted: true, Preis: zeiger(29.99)},
	}
}

// stufe ist der Füllstand wie in Spooly: crit unter 8 %, low unter 25 %.
func (sp spule) stufe() *string {
	if sp.Groesse <= 0 {
		return nil
	}
	switch p := sp.Rest / sp.Groesse; {
	case p < 0.08:
		return zeiger("crit")
	case p < 0.25:
		return zeiger("low")
	}
	return nil
}

// kosten ist der Anteil einer Spule an einem Druck. Ohne Pro und ohne Preis
// gibt es keine.
func (s *Server) kosten(sp *spule, gramm float64) *float64 {
	if s.abo.Plan == "free" || sp.Preis == nil || sp.Groesse <= 0 {
		return nil
	}
	preis := *sp.Preis
	anteil := gramm * preis / sp.Groesse
	k := runden(anteil)
	return &k
}

func runden(x float64) float64 {
	return math.Round(x*100) / 100
}

// druckKosten sind die Kosten eines Drucks, leer ohne Pro oder ohne Preis.
func (s *Server) druckKosten(d *drucker, p *druck) any {
	var summe float64
	var da bool
	for _, a := range p.Anteile {
		if sp := s.spuleVon(s.zuordnung[slotID(d, a.Platz)]); sp != nil {
			if k := s.kosten(sp, a.Gramm); k != nil {
				summe += *k
				da = true
			}
		}
	}
	if !da {
		return nil
	}
	return runden(summe)
}

// wartungAnlegen gibt einem MK4S einen Wartungsplan, die anderen Drucker
// haben keinen. Wer es aufruft, hält die Sperre.
func (s *Server) wartungAnlegen(d *drucker, modell string) {
	if !strings.Contains(strings.ToUpper(modell), "MK4S") {
		return
	}
	vorlagen := []aufgabe{
		{Name: "Riemen spannen", Interval: 500, Rest: -6},
		{Name: "Düse prüfen", Interval: 250, Rest: 12},
		{Name: "Lüfter reinigen", Interval: 400, Rest: 150},
		{Name: "Führungsstangen schmieren", Interval: 300, Rest: 140},
	}
	for i, v := range vorlagen {
		v.ID = "task_" + d.Key[:6] + "_" + strconv.Itoa(i+1)
		v.PrinterID = d.ID
		s.aufgaben = append(s.aufgaben, &v)
	}
}

func aufgabenStatus(a *aufgabe) string {
	switch {
	case a.Rest <= 0:
		return "due"
	case a.Rest <= a.Interval/4:
		return "soon"
	}
	return "ok"
}

// kontoSetzen stellt den Plan des Testkontos um, nur für den Lauf.
func (s *Server) kontoSetzen(w http.ResponseWriter, r *http.Request) {
	var in kontoZustand
	if json.NewDecoder(r.Body).Decode(&in) != nil || (in.Plan != "free" && in.Plan != "pro") {
		fehler(w, http.StatusUnprocessableEntity, "invalid", "plan fehlt")
		return
	}
	s.mu.Lock()
	s.abo = in
	s.mu.Unlock()
	schreibe(w, http.StatusOK, in)
}

// POST /api/v1/spools
func (s *Server) spuleAnlegen(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string  `json:"name"`
		ColorHex string  `json:"color_hex"`
		Material string  `json:"material"`
		Groesse  float64 `json:"spool_size_grams"`
		Rest     float64 `json:"remaining_grams"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || in.Material == "" || in.ColorHex == "" || in.Groesse <= 0 || in.Rest > in.Groesse {
		fehler(w, http.StatusUnprocessableEntity, "invalid", "Spule unvollständig")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.abo.Plan == "free" && s.abo.Limit > 0 && len(s.spulen) >= s.abo.Limit {
		text := "Filament-Limit erreicht (" + strconv.Itoa(s.abo.Limit) + "). Upgrade auf Pro für unbegrenzte Filamente."
		schreibe(w, http.StatusForbidden, map[string]any{"detail": map[string]any{"code": "FILAMENT_LIMIT_REACHED", "message": text, "current": len(s.spulen), "limit": s.abo.Limit}})
		return
	}
	nummer := 0
	for _, sp := range s.spulen {
		nummer = max(nummer, sp.Number)
	}
	titel := in.Name
	if titel == "" {
		titel = in.Material
	}
	neu := spule{ID: "sp_" + strconv.Itoa(nummer+1), Number: nummer + 1, Title: titel, Material: in.Material, Farbe: in.ColorHex, Rest: in.Rest, Groesse: in.Groesse}
	s.spulen = append(s.spulen, neu)
	s.zaehler++
	schreibe(w, http.StatusOK, map[string]any{"change_id": s.zaehler, "summary": "Spule angelegt", "spool": map[string]any{"id": neu.ID, "number": neu.Number, "title": neu.Title, "material": neu.Material, "color_hex": neu.Farbe, "remaining_grams": neu.Rest}})
}

// GET /api/v1/statistics
func (s *Server) statistik(w http.ResponseWriter, _ *http.Request) {
	schreibe(w, http.StatusOK, map[string]any{"currency": waehrung, "grams": 2140, "filament_cost": 61.8, "prints": 14})
}

// GET /api/v1/maintenance
func (s *Server) wartung(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	liste := []map[string]any{}
	for _, d := range s.drucker {
		if strings.Contains(strings.ToUpper(d.Model), "MK4S") {
			liste = append(liste, map[string]any{"printer_id": d.ID, "printer": d.Name, "hours": 214.5, "hours_confirmed": false})
		}
	}
	aufgaben := []map[string]any{}
	for _, a := range s.aufgaben {
		aufgaben = append(aufgaben, map[string]any{"id": a.ID, "printer_id": a.PrinterID, "name": a.Name, "status": aufgabenStatus(a), "metric": "hours", "interval": a.Interval, "used": a.Interval - a.Rest, "remaining": a.Rest, "snoozed_until": nil})
	}
	schreibe(w, http.StatusOK, map[string]any{"printers": liste, "tasks": aufgaben})
}

// POST /api/v1/maintenance/tasks/{id}/complete
func (s *Server) erledigt(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.aufgaben {
		if a.ID != r.PathValue("id") {
			continue
		}
		s.zaehler++
		s.aenderung[s.zaehler] = &wartungsAenderung{Aufgabe: a, VorherRest: a.Rest}
		a.Rest = a.Interval
		schreibe(w, http.StatusOK, map[string]any{"change_id": s.zaehler, "summary": a.Name + " erledigt", "completed_at": time.Now().UTC().Format(time.RFC3339)})
		return
	}
	fehler(w, http.StatusNotFound, "not_found", "Aufgabe unbekannt")
}

// POST /api/v1/lan/prusa-connect/changes/{id}/undo
func (s *Server) rueckgaengig(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.aenderung[id]
	switch {
	case err != nil || a == nil:
		fehler(w, http.StatusNotFound, "not_found", "Änderung unbekannt")
	case a.Zurueck:
		fehler(w, http.StatusConflict, "not_undoable", "Diese Änderung ist schon zurückgenommen.")
	default:
		a.Aufgabe.Rest = a.VorherRest
		a.Zurueck = true
		schreibe(w, http.StatusOK, map[string]bool{"ok": true})
	}
}
