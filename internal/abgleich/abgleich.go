package abgleich

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/blanus-1/spooly-connect/internal/datei"
	"github.com/blanus-1/spooly-connect/internal/puffer"
	"github.com/blanus-1/spooly-connect/internal/spooly"
	"github.com/blanus-1/spooly-connect/internal/verbrauch"
	"github.com/blanus-1/spooly-connect/internal/wire"
)

// Host sind die Aufrufe an Connect, die wir brauchen.
type Host interface {
	Devices(ctx context.Context) ([]wire.Device, error)
	Device(ctx context.Context, id string) (wire.Device, error)
	JobHistory(ctx context.Context, id string, from time.Time, cursor string) (wire.JobPage, error)
	Subscribe(ctx context.Context, p wire.SubscribeParams, onWindow func(wire.Window) error) error
	StorageStat(ctx context.Context, storage, path string) (wire.FileInfo, error)
}

// Spooly sind die Aufrufe an spooly.eu, die wir brauchen.
type Spooly interface {
	Gekoppelt() bool
	Abmelden() error
	CodeHolen(ctx context.Context) (spooly.Geraetecode, error)
	Warten(ctx context.Context, code spooly.Geraetecode) error
	DruckerAnmelden(ctx context.Context, d spooly.Drucker) (spooly.AnmeldeAntwort, error)
	StandMelden(ctx context.Context, key string, stand any) (spooly.StandAntwort, error)
	DruckerEntfernen(ctx context.Context, key string) error
}

// Config sind die Bausteine der App.
type Config struct {
	Host        Host
	Spooly      Spooly
	Puffer      *puffer.Puffer
	Datenordner string
	SpoolyURL   string
	Log         *log.Logger
}

const (
	// Wie oft der Stand eines Druckers höchstens ohne Änderung gemeldet wird.
	herzschlag = 60 * time.Second
	// Wie dicht Änderungen aufeinander folgen dürfen.
	mindestAbstand = 10 * time.Second
	// So alt darf die Geräteliste werden, bevor wir sie neu holen.
	listeAlt = 60 * time.Second
	// So weit zurück holen wir beim ersten Mal alte Drucke.
	historieTage = 30
	// So viele Drucke gehen in eine Meldung.
	stapel = 50
	// Fehlercode von bus.subscribe für ein Abo außerhalb der Grenzen.
	codeUngueltigesAbo = 2005
	// So viele Druck-IDs merken wir uns je Drucker, um Doppeltes zu erkennen.
	merkzahl = 200
)

// App ist der Abgleich zwischen Connect und Spooly.
type App struct {
	host   Host
	sp     Spooly
	puffer *puffer.Puffer
	pfad   string
	url    string
	logf   *log.Logger
	jetzt  func() time.Time

	mu         sync.Mutex
	z          Zustand
	modelle    map[string]*Modell
	alle       map[string]bool
	kopplung   *kopplung
	neuVerb    bool
	nachladen  bool
	schmutzig  bool
	geladen    time.Time
	planFehler int
	ctx        context.Context

	wecker chan struct{}
}

// New liest den Zustand aus dem Datenordner. Gestartet wird mit Start.
func New(c Config) *App {
	a := &App{host: c.Host, sp: c.Spooly, puffer: c.Puffer, url: c.SpoolyURL, logf: c.Log}
	if a.logf == nil {
		a.logf = log.New(io.Discard, "", 0)
	}
	a.pfad = filepath.Join(c.Datenordner, "zustand.json")
	a.jetzt = time.Now
	a.modelle = map[string]*Modell{}
	a.alle = map[string]bool{}
	a.wecker = make(chan struct{}, 1)
	a.ctx = context.Background()

	if err := datei.Lesen(a.pfad, &a.z); err != nil && !errors.Is(err, os.ErrNotExist) {
		a.logf.Print("zustand: Datei unlesbar, fange leer an")
		a.z = Zustand{}
	}
	if a.z.Geraete == nil {
		a.z.Geraete = map[string]*Geraet{}
	}
	return a
}

// Start lässt Puffer, Takt und Abo im Hintergrund laufen, bis ctx endet.
func (a *App) Start(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	a.mu.Unlock()
	go a.puffer.Abarbeiten(ctx, a.sende)
	go a.takt(ctx)
	go a.abonnieren(ctx)
}

// speichernLog schreibt den Zustand. Der Aufrufer hält a.mu.
func (a *App) speichernLog() {
	a.schmutzig = false
	if err := datei.Schreiben(a.pfad, a.z); err != nil {
		a.logf.Printf("zustand: speichern: %v", err)
	}
}

func (a *App) weckeAbo() {
	select {
	case a.wecker <- struct{}{}:
	default:
	}
}

// takt meldet den Stand der Drucker und holt ab und zu die Geräteliste neu.
func (a *App) takt(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		a.tick(ctx)
	}
}

func (a *App) tick(ctx context.Context) {
	if !a.sp.Gekoppelt() {
		return
	}
	a.mu.Lock()
	veraltet := a.jetzt().Sub(a.geladen) > listeAlt || a.nachladen
	a.nachladen = false
	if a.schmutzig {
		a.speichernLog()
	}
	ids := make([]string, 0, len(a.z.Geraete))
	for id := range a.z.Geraete {
		ids = append(ids, id)
	}
	a.mu.Unlock()

	if veraltet {
		if err := a.ladeGeraete(ctx); err != nil {
			a.logf.Printf("geräte: %v", err)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		a.meldeLive(ctx, id)
	}
}

// abonnieren hält den Ereignisstrom offen, solange gekoppelt ist. Reißt er ab,
// geht es nach einer Pause weiter, ab dem letzten Stand.
func (a *App) abonnieren(ctx context.Context) {
	pause := 5 * time.Second
	for ctx.Err() == nil {
		if !a.sp.Gekoppelt() {
			select {
			case <-a.wecker:
			case <-time.After(5 * time.Second):
			case <-ctx.Done():
			}
			continue
		}

		if err := a.ladeGeraete(ctx); err != nil {
			a.logf.Printf("geräte: %v", err)
		} else {
			a.nachholenAlle(ctx)
		}

		a.mu.Lock()
		p := wire.SubscribeParams{
			Types:      []string{wire.TypeTelemetry, wire.TypeJobStarted, wire.TypeJobSettled},
			Resume:     a.z.Cursor,
			IntervalMS: 1000,
		}
		a.mu.Unlock()

		beginn := a.jetzt()
		err := a.host.Subscribe(ctx, p, func(w wire.Window) error { return a.fenster(ctx, w) })
		if ctx.Err() != nil {
			return
		}
		a.logf.Printf("ereignisse: Abo beendet: %v", err)
		var rpc *wire.RPCError
		if errors.As(err, &rpc) && rpc.Code == codeUngueltigesAbo {
			// Connect kennt den Cursor nicht mehr: ohne ihn neu anfangen.
			a.mu.Lock()
			a.z.Cursor = ""
			a.mu.Unlock()
		}

		if a.jetzt().Sub(beginn) > time.Minute {
			pause = 5 * time.Second
		}
		select {
		case <-time.After(pause):
		case <-ctx.Done():
			return
		}
		pause = min(pause*2, time.Minute)
	}
}

// fenster verarbeitet ein Zeitfenster: erst die Messwerte, dann die Ereignisse,
// damit ein Druckende die letzten Zähler schon kennt.
func (a *App) fenster(ctx context.Context, w wire.Window) error {
	if w.Resync {
		a.logf.Print("ereignisse: Lücke im Strom, lade alles neu")
		if err := a.ladeGeraete(ctx); err == nil {
			a.nachholenAlle(ctx)
		}
	}
	for _, roh := range w.Telemetry {
		a.telemetrie(roh)
	}
	for _, roh := range w.Events {
		a.ereignis(ctx, roh)
	}

	a.mu.Lock()
	if w.Cursor != "" && w.Cursor != a.z.Cursor {
		a.z.Cursor = w.Cursor
		a.schmutzig = true
	}
	a.mu.Unlock()
	return nil
}

func (a *App) telemetrie(roh json.RawMessage) {
	var ev wire.Event
	var s wire.Sample
	if json.Unmarshal(roh, &ev) != nil || ev.Type != wire.TypeTelemetry || json.Unmarshal(ev.Data, &s) != nil || s.Path == "" {
		return
	}
	id := ev.DeviceID()

	a.mu.Lock()
	defer a.mu.Unlock()
	if m := a.modelle[id]; m != nil {
		if m.Dev.State == nil {
			m.Dev.State = map[string]json.RawMessage{}
		}
		m.Dev.State[s.Path] = s.Value
		return
	}
	if !a.alle[id] {
		// Ein Gerät, das wir noch nie gesehen haben: Liste beim nächsten Takt neu holen.
		a.alle[id] = true
		a.nachladen = true
	}
}

func (a *App) ereignis(ctx context.Context, roh json.RawMessage) {
	var ev wire.Event
	if json.Unmarshal(roh, &ev) != nil {
		return
	}
	id := ev.DeviceID()
	switch ev.Type {
	case wire.TypeJobStarted:
		var s wire.JobStarted
		if json.Unmarshal(ev.Data, &s) == nil {
			a.jobBeginn(id, s)
			a.planMerken(ctx, id, s)
		}
	case wire.TypeJobSettled:
		var s wire.JobSettled
		if json.Unmarshal(ev.Data, &s) == nil {
			a.jobEnde(ctx, id, s)
		}
	}
}

// jobBeginn merkt sich die Zähler beim Start. Ohne Kopplung sammeln wir
// nichts. Kommt dasselbe Ereignis nach einem Neustart noch einmal, bleibt der
// Stand vom echten Start.
func (a *App) jobBeginn(id string, s wire.JobStarted) {
	if !a.sp.Gekoppelt() {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	g, m := a.z.Geraete[id], a.modelle[id]
	if g == nil || m == nil || (g.Lauf != nil && g.Lauf.JobID == s.JobID) {
		return
	}
	g.Lauf = verbrauch.Beginn(s.JobID, verbrauch.Plaetze(m.Dev.State))
	a.speichernLog()
}

// jobEnde rechnet den Verbrauch aus und legt die Meldung in den Puffer.
func (a *App) jobEnde(ctx context.Context, id string, s wire.JobSettled) {
	if !a.sp.Gekoppelt() {
		return
	}
	a.mu.Lock()
	g, m := a.z.Geraete[id], a.modelle[id]
	if g == nil || m == nil || slices.Contains(g.Bekannt, s.JobID) {
		a.mu.Unlock()
		return
	}
	lauf := g.Lauf
	a.mu.Unlock()

	// Die Endwerte der Zähler frisch holen, der Strom könnte ein Stück hinterherhinken.
	frisch, err := a.host.Device(ctx, id)

	a.mu.Lock()
	if err == nil && frisch.State != nil {
		m.Dev.State = frisch.State
	}
	dev := m.Dev
	key := g.Key
	a.mu.Unlock()

	plaetze := verbrauch.Plaetze(dev.State)
	var plan map[int]float64
	if s.Outcome == "finished" {
		plan = a.plan(ctx, s.Path)
	}
	if lauf == nil || lauf.JobID != s.JobID {
		// Kein Start gesehen: nur der Planwert ist möglich.
		lauf = &verbrauch.Lauf{JobID: s.JobID}
	}
	auftrag := baueAuftrag(s, plaetze, lauf.Ende(plaetze, plan))

	stand := baueStand(dev, plaetze)
	stand.Jobs = []spooly.Auftrag{auftrag}
	body, err := json.Marshal(stand)
	if err != nil {
		a.logf.Printf("druck %s: %v", s.JobID, err)
		return
	}
	if err := a.puffer.Anhaengen(key, body); err != nil {
		a.logf.Printf("puffer: %v", err)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if g.Lauf != nil && g.Lauf.JobID == s.JobID {
		g.Lauf = nil
	}
	g.Bekannt = merken(g.Bekannt, s.JobID)
	if t := unix(s.Ended); t > g.HistorieBis {
		g.HistorieBis = t
	}
	a.speichernLog()
}

func merken(liste []string, id string) []string {
	liste = append(liste, id)
	if len(liste) > merkzahl {
		liste = liste[len(liste)-merkzahl:]
	}
	return liste
}

// plan holt die Plan-Gramm je T-Index aus der Datei. Das klappt nur, wenn die
// Datei in einem Speicher von Connect liegt. Scheitert es dreimal in Folge,
// lassen wir es.
func (a *App) plan(ctx context.Context, pfad string) map[int]float64 {
	return a.planLesen(ctx, pfad, true)
}

// planMerken liest beim Start, was die Datei an Gramm vorsieht, damit die
// Oberfläche beim laufenden Druck "von X g laut Datei" zeigen kann. Liegt die
// Datei auf dem Drucker, bleibt der Plan leer. Das zählt nicht als Fehlversuch,
// sonst wäre das Lesen am Ende eines Drucks aus dem Speicher bald aus.
func (a *App) planMerken(ctx context.Context, id string, s wire.JobStarted) {
	a.mu.Lock()
	g := a.z.Geraete[id]
	offen := g != nil && g.Lauf != nil && g.Lauf.JobID == s.JobID && g.Lauf.Plan == nil
	a.mu.Unlock()
	if !offen {
		return
	}
	plan := a.planLesen(ctx, s.Path, false)
	if len(plan) == 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if g.Lauf != nil && g.Lauf.JobID == s.JobID {
		g.Lauf.Plan = plan
		a.speichernLog()
	}
}

func (a *App) planLesen(ctx context.Context, pfad string, zaehlen bool) map[int]float64 {
	speicher, rest, ok := strings.Cut(strings.TrimPrefix(pfad, "/"), "/")
	a.mu.Lock()
	aus := a.planFehler >= 3
	a.mu.Unlock()
	if aus || !ok || rest == "" {
		return nil
	}

	info, err := a.host.StorageStat(ctx, speicher, rest)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		if zaehlen {
			a.planFehler++
		}
		return nil
	}
	a.planFehler = 0
	if info.Print == nil {
		return nil
	}
	plan := map[int]float64{}
	for _, f := range info.Print.Filaments {
		if f.FilamentG > 0 {
			plan[f.Index+1] = f.FilamentG
		}
	}
	return plan
}

// ladeGeraete holt die Geräteliste und legt neue Drucker an. Drucker, die in
// Connect nicht mehr vorkommen, räumt aufraeumen weg.
func (a *App) ladeGeraete(ctx context.Context) error {
	devs, err := a.host.Devices(ctx)
	if err != nil {
		return err
	}
	for i := range devs {
		if len(devs[i].State) == 0 {
			if d, err := a.host.Device(ctx, devs[i].ID); err == nil {
				devs[i] = d
			}
		}
	}

	a.mu.Lock()
	gesehen := map[string]bool{}
	serien := map[string]bool{}
	for _, d := range devs {
		a.alle[d.ID] = true
		if !istPrusa(d) || d.Retired {
			continue
		}
		gesehen[d.ID] = true
		if d.Serial != "" {
			serien[d.Serial] = true
		}
		g := a.z.Geraete[d.ID]
		if g == nil {
			g = &Geraet{Key: Schluessel(d.ID)}
			a.z.Geraete[d.ID] = g
		}
		g.Anmeldung = drucker(d)
		m := a.modelle[d.ID]
		if m == nil {
			m = &Modell{}
			a.modelle[d.ID] = m
		}
		m.Dev = d
	}
	var fehlen []string
	for id := range a.z.Geraete {
		if !gesehen[id] {
			fehlen = append(fehlen, id)
		}
	}
	a.geladen = a.jetzt()
	a.speichernLog()
	a.mu.Unlock()

	slices.Sort(fehlen)
	a.aufraeumen(ctx, fehlen, serien)
	return nil
}

// aufraeumen kümmert sich um Drucker, die nicht mehr in der Liste stehen.
// Nur wenn Connect sie als entfernt kennt, löst Spooly sie (2c). Wurde der
// Drucker unter neuer ID wieder angemeldet (gleiche Seriennummer), vergessen
// wir ihn nur.
func (a *App) aufraeumen(ctx context.Context, ids []string, serien map[string]bool) {
	for _, id := range ids {
		d, err := a.host.Device(ctx, id)
		if err != nil || !d.Retired {
			continue
		}
		a.mu.Lock()
		g := a.z.Geraete[id]
		var key string
		var angemeldet bool
		if g != nil {
			key, angemeldet = g.Key, g.Angemeldet
		}
		a.mu.Unlock()
		if g == nil {
			continue
		}

		uebernommen := d.Serial != "" && serien[d.Serial]
		if !uebernommen && angemeldet && a.sp.Gekoppelt() {
			err := a.sp.DruckerEntfernen(ctx, key)
			var api *spooly.APIFehler
			if err != nil && !(errors.As(err, &api) && api.Status == 404) {
				a.logf.Printf("entfernen: %v", err)
				continue
			}
		}

		a.mu.Lock()
		delete(a.z.Geraete, id)
		delete(a.modelle, id)
		a.speichernLog()
		a.mu.Unlock()
	}
}
