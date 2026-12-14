package abgleich

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/blanus-1/spooly-connect/internal/puffer"
	"github.com/blanus-1/spooly-connect/internal/spooly"
	"github.com/blanus-1/spooly-connect/internal/wire"
)

// fakeHost ist Connect im Speicher.
type fakeHost struct {
	mu       sync.Mutex
	devs     map[string]wire.Device
	verlauf  map[string][]wire.Job
	plan     *wire.PrintInfo
	planFehl error
}

func (h *fakeHost) Devices(context.Context) ([]wire.Device, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []wire.Device
	for _, d := range h.devs {
		out = append(out, d)
	}
	return out, nil
}

func (h *fakeHost) Device(_ context.Context, id string) (wire.Device, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	d, ok := h.devs[id]
	if !ok {
		return wire.Device{}, &wire.RPCError{Code: 3000, Message: "kein Gerät"}
	}
	return d, nil
}

func (h *fakeHost) JobHistory(_ context.Context, id string, von time.Time, _ string) (wire.JobPage, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var items []wire.Job
	for _, j := range h.verlauf[id] {
		if j.Ended != nil && !j.Ended.Before(von) {
			items = append(items, j)
		}
	}
	return wire.JobPage{Items: items}, nil
}

func (h *fakeHost) Subscribe(ctx context.Context, _ wire.SubscribeParams, _ func(wire.Window) error) error {
	<-ctx.Done()
	return ctx.Err()
}

func (h *fakeHost) StorageStat(context.Context, string, string) (wire.FileInfo, error) {
	if h.planFehl != nil {
		return wire.FileInfo{}, h.planFehl
	}
	return wire.FileInfo{Print: h.plan}, nil
}

// setzeZaehler ändert die Zähler eines Werkzeugs, wie es ein Druck täte.
func (h *fakeHost) setzeZaehler(id, werkzeug string, e float64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	d := h.devs[id]
	roh, _ := json.Marshal(e)
	d.State["/tools/"+werkzeug+"/odometer_e"] = roh
	h.devs[id] = d
}

// fakeSpooly ist spooly.eu im Speicher.
type fakeSpooly struct {
	mu          sync.Mutex
	gekoppelt   bool
	anmeldungen []spooly.Drucker
	staende     [][]byte
	entfernt    []string
	standFehl   []error
	status      string
	frei        chan struct{}
	codeBlock   bool
	codeDa      chan struct{}
}

func (s *fakeSpooly) Gekoppelt() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gekoppelt
}

func (s *fakeSpooly) Abmelden() error {
	s.mu.Lock()
	s.gekoppelt = false
	s.mu.Unlock()
	return nil
}

func (s *fakeSpooly) CodeHolen(ctx context.Context) (spooly.Geraetecode, error) {
	if s.codeBlock {
		s.codeDa <- struct{}{}
		<-ctx.Done()
		return spooly.Geraetecode{}, ctx.Err()
	}
	return spooly.Geraetecode{DeviceCode: "dc", UserCode: "ABCD-EFGH", VerificationURIComplete: "https://spooly.eu/koppeln?code=ABCD-EFGH", ExpiresIn: 600, Interval: 5}, nil
}

func (s *fakeSpooly) Warten(ctx context.Context, _ spooly.Geraetecode) error {
	select {
	case <-s.frei:
		s.mu.Lock()
		s.gekoppelt = true
		s.mu.Unlock()
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *fakeSpooly) DruckerAnmelden(_ context.Context, d spooly.Drucker) (spooly.AnmeldeAntwort, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.anmeldungen = append(s.anmeldungen, d)
	status := s.status
	if status == "" {
		status = "neu"
	}
	return spooly.AnmeldeAntwort{PrinterID: "p1", Status: status}, nil
}

func (s *fakeSpooly) StandMelden(_ context.Context, _ string, stand any) (spooly.StandAntwort, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.standFehl) > 0 {
		err := s.standFehl[0]
		s.standFehl = s.standFehl[1:]
		if err != nil {
			return spooly.StandAntwort{}, err
		}
	}
	var roh []byte
	switch v := stand.(type) {
	case json.RawMessage:
		roh = v
	default:
		roh, _ = json.Marshal(v)
	}
	s.staende = append(s.staende, roh)
	return spooly.StandAntwort{OK: true}, nil
}

func (s *fakeSpooly) DruckerEntfernen(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entfernt = append(s.entfernt, key)
	return nil
}

func (s *fakeSpooly) letzterStand(t *testing.T) spooly.Stand {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.staende) == 0 {
		t.Fatal("kein Stand angekommen")
	}
	var st spooly.Stand
	if err := json.Unmarshal(s.staende[len(s.staende)-1], &st); err != nil {
		t.Fatal(err)
	}
	return st
}

type aufbau struct {
	app  *App
	host *fakeHost
	sp   *fakeSpooly
	puf  *puffer.Puffer
	jetz *time.Time
}

func neueApp(t *testing.T, state map[string]any) *aufbau {
	t.Helper()
	ordner := t.TempDir()
	h := &fakeHost{devs: map[string]wire.Device{"device-1": geraet(state)}, verlauf: map[string][]wire.Job{}}
	s := &fakeSpooly{gekoppelt: true, frei: make(chan struct{})}
	p := puffer.Oeffnen(filepath.Join(ordner, "puffer.json"), 0, nil)
	a := New(Config{Host: h, Spooly: s, Puffer: p, Datenordner: ordner, SpoolyURL: "https://spooly.eu"})
	jetzt := time.Unix(1765700000, 0)
	a.jetzt = func() time.Time { return jetzt }
	if err := a.ladeGeraete(context.Background()); err != nil {
		t.Fatal(err)
	}
	return &aufbau{app: a, host: h, sp: s, puf: p, jetz: &jetzt}
}

func einKopf() map[string]any {
	m := map[string]any{}
	m["/state"] = "IDLE"
	m["/tools/0/type"] = "FFF_PRINT_HEAD"
	m["/tools/0/active"] = true
	m["/tools/0/odometer_id"] = 3
	m["/tools/0/odometer_e"] = 1000.0
	m["/tools/0/material_package_instance/package/material/abbreviation"] = "PLA"
	m["/tools/0/material_package_instance/package/material/primary_color/color_rgba"] = "#ff8000"
	return m
}

func umschlag(typ string, daten any) json.RawMessage {
	roh, _ := json.Marshal(map[string]any{"type": typ, "subject": "device:device-1", "data": daten})
	return roh
}

// alleSenden gibt jede Meldung im Puffer einmal an die App, wie es Abarbeiten täte.
func (b *aufbau) alleSenden(t *testing.T) []puffer.Ergebnis {
	t.Helper()
	var out []puffer.Ergebnis
	ctx, stop := context.WithCancel(context.Background())
	n := b.puf.Laenge()
	b.puf.Abarbeiten(ctx, func(c context.Context, m puffer.Meldung) puffer.Ergebnis {
		r := b.app.sende(c, m)
		out = append(out, r)
		if len(out) == n {
			stop()
		}
		return r
	})
	return out
}

func TestDruckVonStartBisPuffer(t *testing.T) {
	b := neueApp(t, einKopf())
	ctx := context.Background()

	b.app.jobBeginn("device-1", wire.JobStarted{JobID: "j1", Path: "/usb/box.bgcode"})
	b.host.setzeZaehler("device-1", "0", 2000)
	b.app.jobEnde(ctx, "device-1", wire.JobSettled{
		JobID:   "j1",
		Path:    "/usb/box.bgcode",
		Started: time.Unix(1765700000, 0),
		Ended:   time.Unix(1765706000, 0),
		Outcome: "finished",
	})

	if b.puf.Laenge() != 1 {
		t.Fatalf("Puffer: %d", b.puf.Laenge())
	}
	if r := b.alleSenden(t); len(r) != 1 || r[0] != puffer.Gesendet {
		t.Fatalf("Senden: %v", r)
	}
	if len(b.sp.anmeldungen) != 1 || b.sp.anmeldungen[0].Key != Schluessel("device-1") {
		t.Errorf("Anmeldung: %+v", b.sp.anmeldungen)
	}

	st := b.sp.letzterStand(t)
	if len(st.Jobs) != 1 {
		t.Fatalf("Drucke: %+v", st.Jobs)
	}
	j := st.Jobs[0]
	if j.JobID != "j1" || j.Status != "completed" || len(j.Gemessen) != 1 || j.Gemessen[0].Platz != 1 || j.Gemessen[0].Quelle != "odometer" {
		t.Errorf("Druck: %+v", j)
	}
	if g := j.Gemessen[0].Gramm; g < 2.9 || g > 3.0 {
		t.Errorf("Gramm %v", g)
	}

	// Dasselbe Ereignis nach einem Neustart des Abos legt nichts doppelt an.
	b.app.jobEnde(ctx, "device-1", wire.JobSettled{JobID: "j1", Outcome: "finished"})
	if b.puf.Laenge() != 0 {
		t.Errorf("doppelt im Puffer: %d", b.puf.Laenge())
	}
	// Der laufende Druck ist erledigt und nicht mehr im Zustand.
	if b.app.z.Geraete["device-1"].Lauf != nil {
		t.Error("Lauf nicht aufgeräumt")
	}
}

func TestPlanWennKeinZaehler(t *testing.T) {
	m := einKopf()
	delete(m, "/tools/0/odometer_id")
	delete(m, "/tools/0/odometer_e")
	b := neueApp(t, m)
	b.host.plan = &wire.PrintInfo{Filaments: []wire.PlanFilament{{Index: 0, FilamentG: 12.5}}}

	b.app.jobBeginn("device-1", wire.JobStarted{JobID: "j1"})
	ende := wire.JobSettled{JobID: "j1", Path: "/local/box.bgcode", Started: time.Unix(1, 0), Ended: time.Unix(100, 0), Outcome: "finished"}
	b.app.jobEnde(context.Background(), "device-1", ende)
	b.alleSenden(t)

	j := b.sp.letzterStand(t).Jobs[0]
	if len(j.Gemessen) != 1 || j.Gemessen[0].Quelle != "plan" || j.Gemessen[0].Gramm != 12.5 {
		t.Errorf("Plan: %+v", j.Gemessen)
	}
}

func TestAbbruchBekommtKeinenPlan(t *testing.T) {
	m := einKopf()
	delete(m, "/tools/0/odometer_id")
	b := neueApp(t, m)
	b.host.plan = &wire.PrintInfo{Filaments: []wire.PlanFilament{{Index: 0, FilamentG: 12.5}}}

	b.app.jobBeginn("device-1", wire.JobStarted{JobID: "j1"})
	b.app.jobEnde(context.Background(), "device-1", wire.JobSettled{JobID: "j1", Path: "/local/x.bgcode", Ended: time.Unix(100, 0), Outcome: "cancelled"})
	b.alleSenden(t)

	if j := b.sp.letzterStand(t).Jobs[0]; len(j.Gemessen) != 0 || j.Status != "cancelled" {
		t.Errorf("Abbruch: %+v", j)
	}
}

func TestPlanScheitertDreimalDannAus(t *testing.T) {
	b := neueApp(t, einKopf())
	b.host.planFehl = errors.New("keine Berechtigung")
	for i := 0; i < 5; i++ {
		b.app.plan(context.Background(), "/usb/x.bgcode")
	}
	if b.app.planFehler != 3 {
		t.Errorf("Fehlversuche %d, erwartet 3 (danach ruhig)", b.app.planFehler)
	}
}

func TestOhneKopplungNichtsSammeln(t *testing.T) {
	b := neueApp(t, einKopf())
	b.sp.gekoppelt = false
	b.app.jobBeginn("device-1", wire.JobStarted{JobID: "j1"})
	b.app.jobEnde(context.Background(), "device-1", wire.JobSettled{JobID: "j1", Ended: time.Unix(5, 0)})
	if b.puf.Laenge() != 0 || b.app.z.Geraete["device-1"].Lauf != nil {
		t.Error("ohne Kopplung darf nichts gespeichert werden")
	}
}

func TestLaufUeberlebtNeustartDerApp(t *testing.T) {
	b := neueApp(t, einKopf())
	b.app.jobBeginn("device-1", wire.JobStarted{JobID: "j1"})
	// Zweites Ereignis zum selben Druck (Replay) darf den Start nicht überschreiben.
	b.host.setzeZaehler("device-1", "0", 1500)
	b.app.telemetrie(umschlag(wire.TypeTelemetry, wire.Sample{Path: "/tools/0/odometer_e", Value: json.RawMessage(`1500`)}))
	b.app.jobBeginn("device-1", wire.JobStarted{JobID: "j1"})

	a2 := New(Config{Host: b.host, Spooly: b.sp, Puffer: b.puf, Datenordner: filepath.Dir(b.app.pfad)})
	lauf := a2.z.Geraete["device-1"].Lauf
	if lauf == nil || lauf.JobID != "j1" || *lauf.Start[1].ZaehlerE != 1000 {
		t.Errorf("Lauf nach Neustart: %+v", lauf)
	}
}

func TestTelemetrieAktualisiertModell(t *testing.T) {
	b := neueApp(t, einKopf())
	b.app.telemetrie(umschlag(wire.TypeTelemetry, wire.Sample{Path: "/state", Value: json.RawMessage(`"PRINTING"`)}))
	st := b.app.modelle["device-1"].Dev
	if got := zustandText(st, "/state"); got != "PRINTING" {
		t.Errorf("state = %s", got)
	}

	// Ein unbekanntes Gerät löst ein Neuladen der Liste aus, aber nur einmal.
	fremd, _ := json.Marshal(map[string]any{"type": wire.TypeTelemetry, "subject": "device:neu", "data": wire.Sample{Path: "/state", Value: json.RawMessage(`"IDLE"`)}})
	b.app.telemetrie(fremd)
	b.app.nachladen = false
	b.app.telemetrie(fremd)
	if b.app.nachladen {
		t.Error("Gerät wird bei jedem Fenster neu angefragt")
	}
}

func TestVerlaufInStapeln(t *testing.T) {
	b := neueApp(t, einKopf())
	jetzt := (*b.jetz)
	var zeilen []wire.Job
	for i := 0; i < 120; i++ {
		ende := jetzt.Add(-time.Duration(i+1) * time.Hour)
		zeilen = append(zeilen, wire.Job{ID: fmt.Sprintf("alt-%d", i), Path: "/usb/a.bgcode", Started: ende.Add(-time.Hour), Ended: &ende, Outcome: "finished"})
	}
	// Einer liegt außerhalb der 30 Tage, einer ist schon live gesehen worden.
	alt := jetzt.Add(-40 * 24 * time.Hour)
	zeilen = append(zeilen, wire.Job{ID: "uralt", Started: alt, Ended: &alt, Outcome: "finished"})
	b.host.verlauf["device-1"] = zeilen
	b.app.z.Geraete["device-1"].Bekannt = []string{"alt-0"}

	b.app.nachholen(context.Background(), "device-1")
	if b.puf.Laenge() != 3 {
		t.Fatalf("Meldungen: %d, erwartet 3 (50+50+19)", b.puf.Laenge())
	}
	r := b.alleSenden(t)
	if len(r) != 3 {
		t.Fatalf("Senden: %v", r)
	}
	b.sp.mu.Lock()
	var summe int
	for _, roh := range b.sp.staende {
		var st spooly.Stand
		if err := json.Unmarshal(roh, &st); err != nil {
			t.Fatal(err)
		}
		summe += len(st.Jobs)
		if len(st.Jobs) > 50 {
			t.Errorf("Stapel mit %d Drucken", len(st.Jobs))
		}
		for _, j := range st.Jobs {
			if j.JobID == "uralt" || j.JobID == "alt-0" || len(j.Gemessen) != 0 {
				t.Errorf("falscher Druck im Verlauf: %+v", j)
			}
		}
	}
	b.sp.mu.Unlock()
	if summe != 119 {
		t.Errorf("Drucke gesamt: %d", summe)
	}
	g := b.app.z.Geraete["device-1"]
	if !g.HistorieOK || g.HistorieBis == 0 {
		t.Errorf("Verlauf nicht als erledigt vermerkt: %+v", g)
	}

	// Zweiter Lauf holt nichts mehr.
	b.app.nachholen(context.Background(), "device-1")
	if b.puf.Laenge() != 0 {
		t.Errorf("zweiter Lauf schickt %d", b.puf.Laenge())
	}
}

func TestSendeFehlerwege(t *testing.T) {
	b := neueApp(t, einKopf())
	fehler := func(status int, code, text string) error {
		return &spooly.APIFehler{Status: status, Code: code, Message: text}
	}
	_ = b.puf.Anhaengen(Schluessel("device-1"), json.RawMessage(`{"firmware":"8.0.2","heads_state":[]}`))
	m, _ := firstMeldung(b.puf)

	// 404: neu anmelden und noch einmal, dann kommt es an.
	b.sp.standFehl = []error{fehler(404, "not_found", "")}
	if r := b.app.sende(context.Background(), m); r != puffer.Gesendet {
		t.Errorf("404: %v", r)
	}
	if len(b.sp.anmeldungen) != 2 {
		t.Errorf("Anmeldungen nach 404: %d", len(b.sp.anmeldungen))
	}

	// 409: Hinweistext merken, die Meldung bleibt für später liegen.
	b.sp.standFehl = []error{fehler(409, "cloud_active", "Dieser Drucker hängt noch an der Prusa-Cloud")}
	if r := b.app.sende(context.Background(), m); r != puffer.Wiederholen {
		t.Errorf("409: %v", r)
	}
	st := b.app.Status()
	if len(st.Printers) != 1 || st.Printers[0].State != "cloud_active" || st.Printers[0].Notice != "Dieser Drucker hängt noch an der Prusa-Cloud" {
		t.Errorf("Status nach 409: %+v", st.Printers)
	}

	// 422 und 413: verwerfen.
	for _, code := range []int{413, 422} {
		b.sp.standFehl = []error{fehler(code, "", "")}
		if r := b.app.sende(context.Background(), m); r != puffer.Verwerfen {
			t.Errorf("%d: %v", code, r)
		}
	}

	// 500, 429 und Netzfehler: später wieder.
	for _, e := range []error{fehler(500, "", ""), fehler(429, "", ""), errors.New("dial tcp: i/o timeout")} {
		b.sp.standFehl = []error{e}
		if r := b.app.sende(context.Background(), m); r != puffer.Wiederholen {
			t.Errorf("%v: %v", e, r)
		}
	}

	// Token weg: wiederholen und den Nutzer um neues Koppeln bitten.
	b.sp.standFehl = []error{spooly.ErrNeuVerbinden}
	if r := b.app.sende(context.Background(), m); r != puffer.Wiederholen {
		t.Errorf("neu verbinden: %v", r)
	}
	if got := b.app.Status().State; got != "reconnect" {
		t.Errorf("Zustand %s", got)
	}

	// Unbekannter Drucker (Schlüssel passt zu nichts): verwerfen.
	if r := b.app.sende(context.Background(), puffer.Meldung{ID: 9, Key: "gibtsnicht"}); r != puffer.Verwerfen {
		t.Errorf("unbekannter Schlüssel: %v", r)
	}
}

func firstMeldung(p *puffer.Puffer) (puffer.Meldung, bool) {
	var got puffer.Meldung
	var ok bool
	ctx, stop := context.WithCancel(context.Background())
	p.Abarbeiten(ctx, func(_ context.Context, m puffer.Meldung) puffer.Ergebnis {
		got, ok = m, true
		stop()
		return puffer.Wiederholen
	})
	return got, ok
}

func TestLiveMeldungDrosselung(t *testing.T) {
	b := neueApp(t, einKopf())
	ctx := context.Background()

	b.app.meldeLive(ctx, "device-1")
	if len(b.sp.staende) != 1 {
		t.Fatalf("erste Meldung fehlt: %d", len(b.sp.staende))
	}
	if b.app.Status().Printers[0].SpoolyStatus != "new" {
		t.Errorf("Spooly-Status: %+v", b.app.Status().Printers)
	}

	// Nichts geändert, keine Minute vergangen: nichts schicken.
	*b.jetz = b.jetz.Add(20 * time.Second)
	b.app.meldeLive(ctx, "device-1")
	if len(b.sp.staende) != 1 {
		t.Errorf("zu früh gemeldet: %d", len(b.sp.staende))
	}

	// Geändert und mehr als 10 Sekunden her: melden.
	b.app.telemetrie(umschlag(wire.TypeTelemetry, wire.Sample{Path: "/state", Value: json.RawMessage(`"PRINTING"`)}))
	b.app.meldeLive(ctx, "device-1")
	if len(b.sp.staende) != 2 || b.sp.letzterStand(t).PrinterState != "printing" {
		t.Errorf("Änderung nicht gemeldet: %d", len(b.sp.staende))
	}

	// Ohne Änderung nach einer Minute: Herzschlag.
	*b.jetz = b.jetz.Add(61 * time.Second)
	b.app.meldeLive(ctx, "device-1")
	if len(b.sp.staende) != 3 {
		t.Errorf("Herzschlag fehlt: %d", len(b.sp.staende))
	}
}

func TestLiveFehlerPausiert(t *testing.T) {
	b := neueApp(t, einKopf())
	ctx := context.Background()
	b.sp.standFehl = []error{&spooly.APIFehler{Status: 403, Code: "feature_disabled"}}
	b.app.meldeLive(ctx, "device-1")
	st := b.app.Status().Printers[0]
	if st.NoticeCode != "not_enabled" {
		t.Errorf("Hinweis: %+v", st)
	}
	// Pause: der nächste Takt lässt den Drucker in Ruhe.
	*b.jetz = b.jetz.Add(2 * time.Minute)
	b.app.meldeLive(ctx, "device-1")
	if len(b.sp.staende) != 0 {
		t.Errorf("während der Pause gemeldet: %d", len(b.sp.staende))
	}
	*b.jetz = b.jetz.Add(4 * time.Minute)
	b.app.meldeLive(ctx, "device-1")
	if len(b.sp.staende) != 1 {
		t.Errorf("nach der Pause nicht gemeldet: %d", len(b.sp.staende))
	}
	if st := b.app.Status().Printers[0]; st.NoticeCode != "" {
		t.Errorf("Hinweis blieb: %+v", st)
	}
}

func TestKopplungUndTrennen(t *testing.T) {
	b := neueApp(t, einKopf())
	b.sp.gekoppelt = false

	st := b.app.Koppeln(context.Background())
	if st.State != "waiting" || st.Code != "ABCD-EFGH" || st.CodeURL != "https://spooly.eu/koppeln?code=ABCD-EFGH" {
		t.Fatalf("Status beim Warten: %+v", st)
	}
	// Ein zweiter Aufruf holt keinen neuen Code.
	if st2 := b.app.Koppeln(context.Background()); st2.Code != st.Code {
		t.Errorf("zweiter Code: %+v", st2)
	}
	// Der Status verrät den Code nicht, den bekommt nur, wer koppeln darf.
	if got := b.app.Status(); got.State != "waiting" || got.Code != "" || got.CodeURL != "" {
		t.Errorf("Status beim Warten: %+v", got)
	}

	close(b.sp.frei)
	warte(t, func() bool { return b.app.Status().State == "paired" })

	_ = b.puf.Anhaengen("k", json.RawMessage(`{}`))
	b.app.z.Geraete["device-1"].Angemeldet = true
	b.app.z.Geraete["device-1"].HistorieOK = true
	st = b.app.Trennen()
	if st.State != "unpaired" || b.sp.gekoppelt || b.puf.Laenge() != 0 {
		t.Errorf("nach Trennen: %+v, gekoppelt %v, Puffer %d", st, b.sp.gekoppelt, b.puf.Laenge())
	}
	if g := b.app.z.Geraete["device-1"]; g.Angemeldet || g.HistorieOK || g.Key != Schluessel("device-1") {
		t.Errorf("Gerät nach Trennen: %+v", g)
	}
}

func warte(t *testing.T, bedingung func() bool) {
	t.Helper()
	ende := time.Now().Add(10 * time.Second)
	for !bedingung() {
		if time.Now().After(ende) {
			t.Fatal("Bedingung blieb aus")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAufraeumenEntferntNurWasConnectEntferntHat(t *testing.T) {
	b := neueApp(t, einKopf())
	ctx := context.Background()
	b.app.z.Geraete["device-1"].Angemeldet = true

	// Das Gerät verschwindet aus der Liste, ist aber nicht als entfernt markiert.
	alt := b.host.devs["device-1"]
	delete(b.host.devs, "device-1")
	b.app.aufraeumen(ctx, []string{"device-1"}, map[string]bool{})
	if len(b.sp.entfernt) != 0 || b.app.z.Geraete["device-1"] == nil {
		t.Fatal("ohne retired darf nichts entfernt werden")
	}

	// Entfernt, ohne neues Gerät mit dieser Seriennummer: Spooly bekommt DELETE.
	alt.Retired = true
	b.host.devs["device-1"] = alt
	b.app.aufraeumen(ctx, []string{"device-1"}, map[string]bool{})
	if len(b.sp.entfernt) != 1 || b.app.z.Geraete["device-1"] != nil {
		t.Errorf("entfernt %v", b.sp.entfernt)
	}
}

func TestAufraeumenUmzugUnterNeuerID(t *testing.T) {
	b := neueApp(t, einKopf())
	b.app.z.Geraete["device-1"].Angemeldet = true
	alt := b.host.devs["device-1"]
	alt.Retired = true
	b.host.devs["device-1"] = alt

	// Dieselbe Seriennummer läuft unter neuer ID weiter: nur vergessen.
	b.app.aufraeumen(context.Background(), []string{"device-1"}, map[string]bool{alt.Serial: true})
	if len(b.sp.entfernt) != 0 || b.app.z.Geraete["device-1"] != nil {
		t.Errorf("entfernt %v, Gerät %v", b.sp.entfernt, b.app.z.Geraete["device-1"])
	}
}

func TestTrennenWaehrendDerCodeGeholtWird(t *testing.T) {
	b := neueApp(t, einKopf())
	b.sp.gekoppelt = false
	b.sp.codeBlock = true
	b.sp.codeDa = make(chan struct{}, 1)

	fertig := make(chan Status, 1)
	go func() { fertig <- b.app.Koppeln(context.Background()) }()
	<-b.sp.codeDa
	b.app.Trennen()

	st := <-fertig
	if st.State != "unpaired" || st.Code != "" {
		t.Errorf("Status: %+v", st)
	}
	if b.app.kopplung != nil || b.sp.gekoppelt {
		t.Errorf("Kopplung nach Trennen: %+v", b.app.kopplung)
	}
}
