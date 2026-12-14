package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/blanus-1/spooly-connect/internal/abgleich"
	"github.com/blanus-1/spooly-connect/internal/materials"
	"github.com/blanus-1/spooly-connect/internal/spooly"
)

type eintrag struct {
	bis  time.Time
	wert any
}

// dienst hält die kurz gemerkten Antworten von Spooly.
type dienst struct {
	mu       sync.Mutex
	speicher map[string]eintrag
	jetzt    func() time.Time
}

// gemerkt liefert die Antwort aus dem Speicher oder holt sie neu.
func gemerkt[T any](d *dienst, schluessel string, holen func() (T, error)) (T, error) {
	d.mu.Lock()
	e, da := d.speicher[schluessel]
	d.mu.Unlock()
	if da && d.jetzt().Before(e.bis) {
		return e.wert.(T), nil
	}
	w, err := holen()
	if err != nil {
		var leer T
		return leer, err
	}
	d.mu.Lock()
	d.speicher[schluessel] = eintrag{bis: d.jetzt().Add(ablauf), wert: w}
	d.mu.Unlock()
	return w, nil
}

func (d *dienst) vergessen() {
	d.mu.Lock()
	clear(d.speicher)
	d.mu.Unlock()
}

func (d *dienst) status(_ context.Context, m Modul, _ anfrage) antwort {
	return jsonAntwort(http.StatusOK, m.Status())
}

func (d *dienst) koppeln(ctx context.Context, m Modul, _ anfrage) antwort {
	return jsonAntwort(http.StatusOK, m.Koppeln(ctx))
}

func (d *dienst) trennen(_ context.Context, m Modul, _ anfrage) antwort {
	st := m.Trennen()
	d.vergessen()
	return jsonAntwort(http.StatusOK, st)
}

// problem ist ein Fehler im Format, das der Client von Connect als ApiError
// liest (code, status und title sind Pflicht).
func problem(status int, code, detail string) antwort {
	return jsonAntwort(status, map[string]any{"code": code, "status": status, "title": "Spooly request failed", "detail": detail})
}

// fehler übersetzt einen Fehler der Spooly-API (Vertrag Abschnitt 5). Ein 401
// geben wir nie weiter: Connect würde darin das Ende der Sitzung lesen.
func fehler(err error) antwort {
	var api *spooly.APIFehler
	switch {
	case errors.Is(err, spooly.ErrNeuVerbinden):
		return problem(http.StatusConflict, "reconnect", "Die Kopplung mit Spooly ist abgelaufen.")
	case errors.Is(err, materials.ErrNichtDa):
		return problem(http.StatusNotFound, "materials_missing", "Materials ist nicht installiert.")
	case errors.As(err, &api):
		switch {
		case api.Status == http.StatusUnauthorized:
			return problem(http.StatusConflict, "reconnect", "Die Kopplung mit Spooly ist abgelaufen.")
		case api.Status >= 500 || api.Status < 400:
			return problem(http.StatusBadGateway, "unreachable", api.Message)
		}
		code := api.Code
		if code == "" {
			code = "spooly_error"
		}
		return problem(api.Status, code, api.Message)
	}
	return problem(http.StatusBadGateway, "unreachable", "Spooly ist nicht erreichbar.")
}

func deref[T any](p *T) T {
	var leer T
	if p == nil {
		return leer
	}
	return *p
}

func (d *dienst) konto(ctx context.Context, m Modul, _ anfrage) antwort {
	ich, err := gemerkt(d, "ich", func() (spooly.Ich, error) { return m.Ich(ctx) })
	if err != nil {
		return fehler(err)
	}
	return jsonAntwort(http.StatusOK, map[string]string{"plan": ich.Account})
}

type spuleAnsicht struct {
	ID        string   `json:"id"`
	Number    *int     `json:"number"`
	Title     string   `json:"title"`
	Material  string   `json:"material,omitempty"`
	Brand     string   `json:"brand,omitempty"`
	Color     string   `json:"color,omitempty"`
	ColorName string   `json:"color_name,omitempty"`
	Finish    string   `json:"finish,omitempty"`
	Remaining *float64 `json:"remaining_g"`
	Full      *float64 `json:"full_g"`
	Location  string   `json:"location,omitempty"`
}

func (d *dienst) spulenListe(ctx context.Context, m Modul) ([]spooly.Spule, error) {
	return gemerkt(d, "spulen", func() ([]spooly.Spule, error) { return m.Spulen(ctx) })
}

func (d *dienst) spulen(ctx context.Context, m Modul, _ anfrage) antwort {
	liste, err := d.spulenListe(ctx, m)
	if err != nil {
		return fehler(err)
	}
	out := make([]spuleAnsicht, 0, len(liste))
	for _, s := range liste {
		out = append(out, spuleAnsicht{
			ID:        s.ID,
			Number:    s.Number,
			Title:     s.Title,
			Material:  deref(s.Material),
			Brand:     deref(s.Manufacturer),
			Color:     deref(s.ColorHex),
			ColorName: deref(s.ColorName),
			Finish:    deref(s.Finish),
			Remaining: s.RemainingGrams,
			Full:      s.SpoolSizeGrams,
			Location:  deref(s.Location),
		})
	}
	return jsonAntwort(http.StatusOK, map[string]any{"spools": out, "recent": d.zuletzt(ctx, m)})
}

// zuletzt sind die Spulen der letzten Drucke, neueste zuerst, höchstens drei.
// Ohne die Drucke von Spooly bleibt die Liste leer.
func (d *dienst) zuletzt(ctx context.Context, m Modul) []string {
	drucke, err := gemerkt(d, "drucke", func() ([]spooly.Druck, error) { return m.Drucke(ctx, 100) })
	out := []string{}
	if err != nil {
		return out
	}
	drucke = slices.Clone(drucke)
	slices.SortStableFunc(drucke, func(x, y spooly.Druck) int { return strings.Compare(deref(y.FinishedAt), deref(x.FinishedAt)) })
	for _, dr := range drucke {
		for _, s := range dr.Spools {
			if id := deref(s.ID); id != "" && !slices.Contains(out, id) && len(out) < 3 {
				out = append(out, id)
			}
		}
	}
	return out
}

type spuleKurz struct {
	ID       string `json:"id"`
	Number   *int   `json:"number"`
	Title    string `json:"title"`
	Material string `json:"material,omitempty"`
	Color    string `json:"color,omitempty"`
}

type platzAnsicht struct {
	Nr       int        `json:"nr"`
	Present  bool       `json:"present"`
	Material string     `json:"material,omitempty"`
	Color    string     `json:"color,omitempty"`
	NFC      bool       `json:"nfc"`
	Active   bool       `json:"active"`
	SlotID   string     `json:"slot_id,omitempty"`
	Spool    *spuleKurz `json:"spool"`
}

type druckerAnsicht struct {
	DeviceID string              `json:"device_id"`
	Key      string              `json:"key"`
	Name     string              `json:"name"`
	Model    string              `json:"model,omitempty"`
	Firmware string              `json:"firmware,omitempty"`
	Online   bool                `json:"online"`
	State    string              `json:"state"`
	Measured bool                `json:"measured"`
	Linked   bool                `json:"linked"`
	Slots    []platzAnsicht      `json:"slots"`
	Print    *abgleich.DruckInfo `json:"print,omitempty"`
}

var zahlen = regexp.MustCompile(`\d+`)

// ordnung macht aus "1-2" oder "HT1-1" die Zahlen darin, zum Sortieren.
func ordnung(slot string) []int {
	var z []int
	for _, t := range zahlen.FindAllString(slot, -1) {
		n, _ := strconv.Atoi(t)
		z = append(z, n)
	}
	return z
}

// verknuepfen ordnet die Slots von Spooly den Plätzen aus Connect zu. Spooly
// nennt nur den Druckernamen und eine Bezeichnung wie "1-2". Die Zuordnung gilt
// deshalb nur, wenn der Name eindeutig ist und Spooly genauso viele Slots hat
// wie Connect Plätze. Dann gehört der n-te Slot nach Bezeichnung zum Platz n.
func verknuepfen(geraete []abgleich.GeraetInfo, slots []spooly.Slot) []druckerAnsicht {
	namen := map[string]int{}
	for _, g := range geraete {
		namen[g.Name]++
	}
	out := make([]druckerAnsicht, 0, len(geraete))
	for _, g := range geraete {
		a := druckerAnsicht{
			DeviceID: g.ID,
			Key:      g.Key,
			Name:     g.Name,
			Model:    g.Model,
			Firmware: g.Firmware,
			Online:   g.Online,
			State:    g.State,
			Measured: g.Measured,
			Slots:    make([]platzAnsicht, 0, len(g.Slots)),
			Print:    g.Print,
		}
		var seine []spooly.Slot
		if namen[g.Name] == 1 {
			for _, s := range slots {
				if s.Printer == g.Name {
					seine = append(seine, s)
				}
			}
		}
		a.Linked = len(seine) > 0 && len(seine) == len(g.Slots)
		if a.Linked {
			slices.SortStableFunc(seine, func(x, y spooly.Slot) int { return slices.Compare(ordnung(x.Slot), ordnung(y.Slot)) })
		}
		for i, p := range g.Slots {
			pa := platzAnsicht{Nr: p.Nr, Present: p.Present, Material: p.Material, Color: p.Color, NFC: p.NFC, Active: p.Active}
			if a.Linked {
				s := seine[i]
				pa.SlotID = deref(s.SlotID)
				if s.Spool != nil {
					pa.Spool = &spuleKurz{ID: s.Spool.ID, Number: s.Spool.Number, Title: s.Spool.Title, Material: deref(s.Spool.Material), Color: deref(s.Spool.ColorHex)}
				}
			}
			a.Slots = append(a.Slots, pa)
		}
		out = append(out, a)
	}
	return out
}

// spoolyZustand sagt, ob Spooly gerade zu erreichen ist: ok, unpaired,
// waiting, reconnect, not_enabled oder unreachable.
func spoolyZustand(st abgleich.Status, err error) string {
	if st.State != "paired" {
		return st.State
	}
	var api *spooly.APIFehler
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, spooly.ErrNeuVerbinden):
		return "reconnect"
	case spooly.NichtFreigeschaltet(err):
		return "not_enabled"
	case errors.As(err, &api) && api.Status == http.StatusUnauthorized:
		return "reconnect"
	}
	return "unreachable"
}

func (d *dienst) slotsListe(ctx context.Context, m Modul) ([]spooly.Slot, error) {
	return gemerkt(d, "slots", func() ([]spooly.Slot, error) { return m.Slots(ctx) })
}

func (d *dienst) plaetze(ctx context.Context, m Modul, _ anfrage) antwort {
	st := m.Status()
	var slots []spooly.Slot
	var err error
	if st.State == "paired" {
		slots, err = d.slotsListe(ctx, m)
	}
	return jsonAntwort(http.StatusOK, map[string]any{
		"spooly":   spoolyZustand(st, err),
		"printers": verknuepfen(m.Geraete(), slots),
	})
}

func lies(req anfrage, ziel any) *antwort {
	if err := json.Unmarshal(req.Body, ziel); err != nil {
		a := problem(http.StatusBadRequest, "bad_request", "Anfrage nicht lesbar")
		return &a
	}
	return nil
}

func (d *dienst) setzen(ctx context.Context, m Modul, req anfrage) antwort {
	var b struct {
		SlotID       string `json:"slot_id"`
		SpoolID      string `json:"spool_id"`
		ConfirmColor bool   `json:"confirm_color"`
	}
	if a := lies(req, &b); a != nil {
		return *a
	}
	if b.SlotID == "" || b.SpoolID == "" {
		return problem(http.StatusBadRequest, "bad_request", "slot_id und spool_id fehlen")
	}
	err := m.SlotZuordnen(ctx, b.SlotID, b.SpoolID, b.ConfirmColor)
	d.vergessen()
	if err != nil {
		return fehler(err)
	}
	return jsonAntwort(http.StatusOK, map[string]bool{"ok": true})
}

func (d *dienst) leeren(ctx context.Context, m Modul, req anfrage) antwort {
	var b struct {
		SlotID string `json:"slot_id"`
	}
	if a := lies(req, &b); a != nil {
		return *a
	}
	if b.SlotID == "" {
		return problem(http.StatusBadRequest, "bad_request", "slot_id fehlt")
	}
	err := m.SlotLeeren(ctx, b.SlotID)
	d.vergessen()
	if err != nil {
		return fehler(err)
	}
	return jsonAntwort(http.StatusOK, map[string]bool{"ok": true})
}

type jobSpule struct {
	ID     string  `json:"id,omitempty"`
	Number *int    `json:"number"`
	Title  string  `json:"title"`
	Color  string  `json:"color,omitempty"`
	Grams  float64 `json:"grams"`
}

// jobAnsicht ist, was die Spalte "Spooly" je Druck zeigt. state ist measured,
// estimated, running, open oder unknown.
type jobAnsicht struct {
	State  string     `json:"state"`
	Grams  float64    `json:"grams,omitempty"`
	Spools []jobSpule `json:"spools,omitempty"`
}

// maxJobs ist, wie viele Drucke eine Anfrage nachschlagen darf.
const maxJobs = 100

// toleranz ist, wie weit das Ende eines Drucks in Connect und in Spooly
// auseinanderliegen darf.
const toleranz = 5 * time.Minute

func (d *dienst) jobs(ctx context.Context, m Modul, req anfrage) antwort {
	q, _ := url.ParseQuery(req.Query)
	var ids []string
	for _, id := range strings.Split(q.Get("ids"), ",") {
		if id = strings.TrimSpace(id); id != "" && len(ids) < maxJobs {
			ids = append(ids, id)
		}
	}
	out := map[string]jobAnsicht{}
	var drucke []spooly.Druck
	var farben map[string]string
	var verknuepft []druckerAnsicht
	geladen := false
	laden := func() {
		if geladen {
			return
		}
		geladen = true
		drucke, _ = gemerkt(d, "drucke", func() ([]spooly.Druck, error) { return m.Drucke(ctx, 100) })
		farben = map[string]string{}
		if liste, err := d.spulenListe(ctx, m); err == nil {
			for _, s := range liste {
				farben[s.ID] = deref(s.ColorHex)
			}
		}
		slots, _ := d.slotsListe(ctx, m)
		verknuepft = verknuepfen(m.Geraete(), slots)
	}

	for _, id := range ids {
		info, ok := m.Job(id)
		if !ok || m.Status().State != "paired" {
			out[id] = jobAnsicht{State: "unknown"}
			continue
		}
		laden()
		if info.Ended == 0 {
			a := jobAnsicht{State: "running", Grams: info.Grams}
			for _, g := range verknuepft {
				if g.DeviceID != info.DeviceID {
					continue
				}
				for _, p := range g.Slots {
					if p.Nr == info.Slot && p.Spool != nil {
						a.Spools = []jobSpule{{ID: p.Spool.ID, Number: p.Spool.Number, Title: p.Spool.Title, Color: p.Spool.Color, Grams: info.Grams}}
					}
				}
			}
			out[id] = a
			continue
		}
		dr := passender(drucke, info)
		if dr == nil {
			out[id] = jobAnsicht{State: "unknown"}
			continue
		}
		a := jobAnsicht{State: "estimated"}
		if info.Measured {
			a.State = "measured"
		}
		for _, s := range dr.Spools {
			a.Grams += s.Grams
			a.Spools = append(a.Spools, jobSpule{ID: deref(s.ID), Number: s.Number, Title: s.Title, Color: farben[deref(s.ID)], Grams: s.Grams})
		}
		if len(a.Spools) == 0 {
			a = jobAnsicht{State: "open"}
		}
		out[id] = a
	}
	return jsonAntwort(http.StatusOK, map[string]any{"jobs": out})
}

// passender sucht den Druck in Spooly, der zu einem Druck aus Connect gehört:
// gleicher Drucker, Ende innerhalb von toleranz. Bei mehreren gewinnt der
// nächste, bei gleichem Abstand der mit gleichem Dateinamen.
func passender(drucke []spooly.Druck, j abgleich.JobInfo) *spooly.Druck {
	ende := time.Unix(j.Ended, 0)
	var beste *spooly.Druck
	var abstand time.Duration
	for i := range drucke {
		dr := &drucke[i]
		if deref(dr.Printer) != j.Printer || dr.FinishedAt == nil {
			continue
		}
		t, err := time.Parse(time.RFC3339, *dr.FinishedAt)
		if err != nil {
			continue
		}
		ab := t.Sub(ende).Abs()
		if ab > toleranz {
			continue
		}
		if beste == nil || ab < abstand || (ab == abstand && strings.EqualFold(deref(dr.Name), j.File)) {
			beste, abstand = dr, ab
		}
	}
	return beste
}

func (d *dienst) platzVon(m Modul) materials.Platz {
	geraete := m.Geraete()
	return func(geraeteID, werkzeug string) (string, int, bool) {
		for _, g := range geraete {
			if g.ID != geraeteID {
				continue
			}
			for _, p := range g.Slots {
				if p.Tool == werkzeug {
					return g.Key, p.Nr, true
				}
			}
		}
		return "", 0, false
	}
}

func (d *dienst) materials(ctx context.Context, m Modul, _ anfrage) antwort {
	b, err := m.Materials(ctx, d.platzVon(m))
	if errors.Is(err, materials.ErrNichtDa) {
		return jsonAntwort(http.StatusOK, map[string]any{"available": false, "spools": []materials.Spule{}})
	}
	if err != nil {
		return fehler(err)
	}
	return jsonAntwort(http.StatusOK, map[string]any{"available": true, "truncated": b.Gekuerzt, "spools": b.Spulen})
}

type uebernahmeAntwort struct {
	Found     int                      `json:"found"`
	New       int                      `json:"new"`
	Existing  int                      `json:"existing"`
	Fit       int                      `json:"fit"`
	Limit     *int                     `json:"limit"`
	Pro       bool                     `json:"pro"`
	Created   int                      `json:"created"`
	Assigned  int                      `json:"assigned"`
	Truncated bool                     `json:"truncated,omitempty"`
	Spools    []spooly.UebernahmeZeile `json:"spools"`
}

func (d *dienst) uebernahme(ctx context.Context, m Modul, req anfrage) antwort {
	var b struct {
		DryRun      bool     `json:"dry_run"`
		OnlyFitting bool     `json:"only_fitting"`
		IDs         []string `json:"ids"`
	}
	if a := lies(req, &b); a != nil {
		return *a
	}
	bestand, err := m.Materials(ctx, d.platzVon(m))
	if err != nil {
		return fehler(err)
	}
	spulen := bestand.Spulen
	if len(b.IDs) > 0 {
		spulen = slices.DeleteFunc(slices.Clone(spulen), func(s materials.Spule) bool { return !slices.Contains(b.IDs, s.MaterialsID) })
	}
	r, err := m.Uebernehmen(ctx, spooly.UebernahmeAnfrage{DryRun: b.DryRun, NurWasPasst: b.OnlyFitting, Spools: spulen})
	if !b.DryRun {
		d.vergessen()
	}
	if err != nil {
		return fehler(err)
	}
	if r.Spulen == nil {
		r.Spulen = []spooly.UebernahmeZeile{}
	}
	return jsonAntwort(http.StatusOK, uebernahmeAntwort{
		Found:     r.Gefunden,
		New:       r.Neu,
		Existing:  r.SchonDa,
		Fit:       r.Passen,
		Limit:     r.Limit,
		Pro:       r.Pro,
		Created:   r.Angelegt,
		Assigned:  r.Zugeordnet,
		Truncated: bestand.Gekuerzt,
		Spools:    r.Spulen,
	})
}
