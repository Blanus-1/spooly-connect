package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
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

// problemMit trägt zusätzlich params, die der Client als ApiError.params liest.
func problemMit(status int, code, detail string, params map[string]any) antwort {
	return jsonAntwort(status, map[string]any{"code": code, "status": status, "title": "Spooly request failed", "detail": detail, "params": params})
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
		if api.Limit > 0 {
			return problemMit(api.Status, code, api.Message, map[string]any{"limit": api.Limit, "current": api.Aktuell})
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
	k, err := gemerkt(d, "konto", func() (spooly.Konto, error) { return m.Konto(ctx) })
	if err != nil {
		return fehler(err)
	}
	return jsonAntwort(http.StatusOK, k)
}

type spuleAnsicht struct {
	ID           string   `json:"id"`
	Number       *int     `json:"number"`
	Title        string   `json:"title"`
	Material     string   `json:"material,omitempty"`
	Brand        string   `json:"brand,omitempty"`
	Color        string   `json:"color,omitempty"`
	ColorName    string   `json:"color_name,omitempty"`
	Finish       string   `json:"finish,omitempty"`
	Remaining    *float64 `json:"remaining_g"`
	Full         *float64 `json:"full_g"`
	Location     string   `json:"location,omitempty"`
	FillLevel    string   `json:"fill_level,omitempty"`
	LabelPrinted bool     `json:"label_printed"`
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
			ID:           s.ID,
			Number:       s.Number,
			Title:        s.Title,
			Material:     deref(s.Material),
			Brand:        deref(s.Manufacturer),
			Color:        deref(s.ColorHex),
			ColorName:    deref(s.ColorName),
			Finish:       deref(s.Finish),
			Remaining:    s.RemainingGrams,
			Full:         s.SpoolSizeGrams,
			Location:     deref(s.Location),
			FillLevel:    deref(s.FillLevel),
			LabelPrinted: s.LabelPrinted,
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
	ID        string   `json:"id"`
	Number    *int     `json:"number"`
	Title     string   `json:"title"`
	Material  string   `json:"material,omitempty"`
	Color     string   `json:"color,omitempty"`
	Remaining *float64 `json:"remaining_g"`
	FillLevel string   `json:"fill_level,omitempty"`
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

// ansicht legt die Plätze von Spooly über die Plätze aus Connect, nach der
// Nummer des Platzes. Ohne Autopilot in Spooly bleibt der Drucker nur lesend.
func ansicht(g abgleich.GeraetInfo, pl spooly.Plaetze) druckerAnsicht {
	a := druckerAnsicht{
		DeviceID: g.ID,
		Key:      g.Key,
		Name:     g.Name,
		Model:    g.Model,
		Firmware: g.Firmware,
		Online:   g.Online,
		State:    g.State,
		Measured: g.Measured,
		Linked:   pl.Autopilot && len(pl.Slots) > 0,
		Slots:    make([]platzAnsicht, 0, len(g.Slots)),
		Print:    g.Print,
	}
	for _, p := range g.Slots {
		pa := platzAnsicht{Nr: p.Nr, Present: p.Present, Material: p.Material, Color: p.Color, NFC: p.NFC, Active: p.Active}
		if a.Linked {
			if i := slices.IndexFunc(pl.Slots, func(s spooly.Platz) bool { return s.Platz == p.Nr }); i >= 0 {
				s := pl.Slots[i]
				pa.SlotID = s.SlotID
				if s.Spool != nil {
					pa.Spool = &spuleKurz{ID: s.Spool.ID, Number: s.Spool.Number, Title: s.Spool.Title, Material: deref(s.Spool.Material), Color: deref(s.Spool.ColorHex), Remaining: s.Spool.RemainingGrams, FillLevel: deref(s.Spool.FillLevel)}
				}
			}
		}
		a.Slots = append(a.Slots, pa)
	}
	return a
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

func (d *dienst) plaetzeVon(ctx context.Context, m Modul, key string) (spooly.Plaetze, error) {
	return gemerkt(d, "plaetze:"+key, func() (spooly.Plaetze, error) { return m.Plaetze(ctx, key) })
}

// unbekannt ist die Antwort von Spooly, wenn es den Drucker noch nicht kennt.
func unbekannt(err error) bool {
	var api *spooly.APIFehler
	return errors.As(err, &api) && api.Status == http.StatusNotFound
}

func (d *dienst) plaetze(ctx context.Context, m Modul, _ anfrage) antwort {
	st := m.Status()
	var err error
	geraete := m.Geraete()
	out := make([]druckerAnsicht, 0, len(geraete))
	for _, g := range geraete {
		var pl spooly.Plaetze
		if st.State == "paired" {
			var e error
			if pl, e = d.plaetzeVon(ctx, m, g.Key); e != nil && !unbekannt(e) && err == nil {
				err = e
			}
		}
		out = append(out, ansicht(g, pl))
	}
	return jsonAntwort(http.StatusOK, map[string]any{"spooly": spoolyZustand(st, err), "printers": out})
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
	ID       string   `json:"id,omitempty"`
	Number   *int     `json:"number"`
	Title    string   `json:"title"`
	Color    string   `json:"color,omitempty"`
	Material string   `json:"material,omitempty"`
	Grams    float64  `json:"grams"`
	Cost     *float64 `json:"cost"`
}

// jobAnsicht ist, was die Spalte "Spooly" und die Seite eines Drucks je Druck
// zeigen. state ist measured, estimated, running, open oder unknown. Kosten
// kennt Spooly nur mit Pro und mit Preis.
type jobAnsicht struct {
	State    string     `json:"state"`
	Grams    float64    `json:"grams,omitempty"`
	Spools   []jobSpule `json:"spools,omitempty"`
	Cost     *float64   `json:"cost"`
	Currency string     `json:"currency,omitempty"`
	DeviceID string     `json:"device_id,omitempty"`
	PrintID  string     `json:"print_id,omitempty"`
}

// maxJobs ist, wie viele Drucke eine Anfrage nachschlagen darf.
const maxJobs = 100

func (d *dienst) jobs(ctx context.Context, m Modul, req anfrage) antwort {
	q, _ := url.ParseQuery(req.Query)
	var ids []string
	out := map[string]jobAnsicht{}
	for _, id := range strings.Split(q.Get("ids"), ",") {
		if id = strings.TrimSpace(id); id != "" && len(ids) < maxJobs {
			ids = append(ids, id)
			out[id] = jobAnsicht{State: "unknown"}
		}
	}
	if len(ids) == 0 || m.Status().State != "paired" {
		return jsonAntwort(http.StatusOK, map[string]any{"jobs": out})
	}
	geraete := m.Geraete()

	// Der laufende Druck kommt vom Drucker, die Spule vom Platz in Spooly.
	var fertig []string
	for _, id := range ids {
		info, ok := m.Job(id)
		if !ok {
			fertig = append(fertig, id)
			continue
		}
		a := jobAnsicht{State: "running", Grams: info.Grams, DeviceID: info.DeviceID}
		for _, g := range geraete {
			if g.ID != info.DeviceID {
				continue
			}
			pl, _ := d.plaetzeVon(ctx, m, g.Key)
			for _, p := range pl.Slots {
				if p.Platz == info.Slot && p.Spool != nil {
					a.Spools = []jobSpule{{ID: p.Spool.ID, Number: p.Spool.Number, Title: p.Spool.Title, Color: deref(p.Spool.ColorHex), Material: deref(p.Spool.Material), Grams: info.Grams}}
				}
			}
		}
		out[id] = a
	}

	// Alles andere fragen wir je Drucker bei Spooly. Wen es nicht kennt,
	// den lässt es weg.
	if len(fertig) == 0 {
		return jsonAntwort(http.StatusOK, map[string]any{"jobs": out})
	}
	var spulen map[string]spooly.Spule
	for _, g := range geraete {
		drucke, err := m.Auftraege(ctx, g.Key, fertig)
		if err != nil {
			continue
		}
		if spulen == nil {
			spulen = map[string]spooly.Spule{}
			if liste, err := d.spulenListe(ctx, m); err == nil {
				for _, s := range liste {
					spulen[s.ID] = s
				}
			}
		}
		for _, dr := range drucke {
			if _, gefragt := out[dr.JobID]; gefragt {
				out[dr.JobID] = jobAus(dr, spulen, g.ID)
			}
		}
	}
	return jsonAntwort(http.StatusOK, map[string]any{"jobs": out})
}

// jobAus macht aus dem Druck in Spooly, was die Spalte zeigt. geraet ist der
// Drucker in Connect, bei dem Spooly den Auftrag kennt.
func jobAus(dr spooly.JobDruck, spulen map[string]spooly.Spule, geraet string) jobAnsicht {
	a := jobAnsicht{State: "estimated", Grams: dr.Grams, Cost: dr.Cost, Currency: dr.Currency, DeviceID: geraet, PrintID: dr.PrintID}
	switch {
	case dr.Offen || len(dr.Spools) == 0:
		return jobAnsicht{State: "open", DeviceID: geraet, PrintID: dr.PrintID}
	case dr.Status == "printing" || dr.Status == "paused":
		a.State = "running"
	case dr.Gemessen:
		a.State = "measured"
	}
	for _, s := range dr.Spools {
		sp := spulen[deref(s.ID)]
		a.Spools = append(a.Spools, jobSpule{ID: deref(s.ID), Number: s.Number, Title: s.Title, Color: deref(sp.ColorHex), Material: deref(sp.Material), Grams: s.Grams, Cost: s.Cost})
	}
	return a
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
