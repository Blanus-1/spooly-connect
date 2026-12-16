package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/blanus-1/spooly-connect/internal/abgleich"
	"github.com/blanus-1/spooly-connect/internal/materials"
	"github.com/blanus-1/spooly-connect/internal/spooly"
	"github.com/blanus-1/spooly-connect/internal/wire"
)

type fake struct {
	aufrufe     []string
	state       string
	geraete     []abgleich.GeraetInfo
	jobs        map[string]abgleich.JobInfo
	spulen      []spooly.Spule
	plaetze     map[string]spooly.Plaetze
	auftraege   map[string][]spooly.JobDruck
	konto       spooly.Konto
	drucke      []spooly.Druck
	bestand     materials.Bestand
	matFehl     error
	fehler      error
	gesetzt     []string
	uebernommen spooly.UebernahmeAnfrage
	angelegt    []spooly.NeueSpule
	statistik   spooly.Statistik
	wartung     spooly.Wartung
	erledigt    []string
	zurueck     []int
}

func (f *fake) Status() abgleich.Status {
	f.aufrufe = append(f.aufrufe, "status")
	st := f.state
	if st == "" {
		st = "paired"
	}
	return abgleich.Status{State: st, Printers: []abgleich.DruckerStatus{}}
}

func (f *fake) Koppeln(context.Context) abgleich.Status {
	f.aufrufe = append(f.aufrufe, "koppeln")
	return abgleich.Status{State: "waiting", Code: "ABCD-EFGH", Printers: []abgleich.DruckerStatus{}}
}

func (f *fake) Trennen() abgleich.Status {
	f.aufrufe = append(f.aufrufe, "trennen")
	return abgleich.Status{State: "unpaired", Printers: []abgleich.DruckerStatus{}}
}

func (f *fake) Geraete() []abgleich.GeraetInfo { return f.geraete }

func (f *fake) Job(id string) (abgleich.JobInfo, bool) {
	j, ok := f.jobs[id]
	return j, ok
}

func (f *fake) Konto(context.Context) (spooly.Konto, error) {
	f.aufrufe = append(f.aufrufe, "konto")
	return f.konto, f.fehler
}

func (f *fake) Spulen(context.Context) ([]spooly.Spule, error) {
	f.aufrufe = append(f.aufrufe, "spulen")
	return f.spulen, f.fehler
}

func (f *fake) Plaetze(_ context.Context, key string) (spooly.Plaetze, error) {
	f.aufrufe = append(f.aufrufe, "plaetze")
	if f.fehler != nil {
		return spooly.Plaetze{}, f.fehler
	}
	p, ok := f.plaetze[key]
	if !ok {
		return spooly.Plaetze{}, &spooly.APIFehler{Status: 404, Code: "not_found"}
	}
	return p, nil
}

func (f *fake) Auftraege(_ context.Context, key string, ids []string) ([]spooly.JobDruck, error) {
	f.aufrufe = append(f.aufrufe, "auftraege:"+key+":"+strings.Join(ids, ","))
	return f.auftraege[key], f.fehler
}

func (f *fake) Drucke(context.Context, int) ([]spooly.Druck, error) {
	f.aufrufe = append(f.aufrufe, "drucke")
	return f.drucke, f.fehler
}

func (f *fake) SlotZuordnen(_ context.Context, slotID, spuleID string, farbeOK bool) error {
	f.gesetzt = append(f.gesetzt, slotID+"="+spuleID)
	if farbeOK {
		return nil
	}
	return f.fehler
}

func (f *fake) SlotLeeren(_ context.Context, slotID string) error {
	f.gesetzt = append(f.gesetzt, slotID+"=")
	return f.fehler
}

func (f *fake) Uebernehmen(_ context.Context, a spooly.UebernahmeAnfrage) (spooly.UebernahmeAntwort, error) {
	f.uebernommen = a
	return spooly.UebernahmeAntwort{Gefunden: 2, Neu: 2, Passen: 1}, f.fehler
}

func (f *fake) Materials(context.Context, materials.Platz) (materials.Bestand, error) {
	return f.bestand, f.matFehl
}

func (f *fake) SpuleAnlegen(_ context.Context, n spooly.NeueSpule) (spooly.Aenderung, error) {
	f.angelegt = append(f.angelegt, n)
	return spooly.Aenderung{ChangeID: 5, Spool: &spooly.PlatzSpule{ID: "neu1", Number: zahl(77), Title: n.Material}}, f.fehler
}

func (f *fake) Statistik(context.Context, int, int) (spooly.Statistik, error) {
	f.aufrufe = append(f.aufrufe, "statistik")
	return f.statistik, f.fehler
}

func (f *fake) Wartung(context.Context) (spooly.Wartung, error) {
	f.aufrufe = append(f.aufrufe, "wartung")
	return f.wartung, f.fehler
}

func (f *fake) WartungErledigt(_ context.Context, aufgabe string) (spooly.Aenderung, error) {
	f.erledigt = append(f.erledigt, aufgabe)
	return spooly.Aenderung{ChangeID: 9}, f.fehler
}

func (f *fake) AenderungZurueck(_ context.Context, id int) error {
	f.zurueck = append(f.zurueck, id)
	return f.fehler
}

func rufe(t *testing.T, h wire.Handler, methode, pfad string, extra ...string) antwort {
	t.Helper()
	p := map[string]any{"method": methode, "path": pfad, "principal": "user:1"}
	if len(extra) > 0 {
		p["query"] = extra[0]
	}
	if len(extra) > 1 {
		p["body"] = []byte(extra[1])
	}
	params, _ := json.Marshal(p)
	roh, err := h(context.Background(), params)
	if err != nil {
		t.Fatal(err)
	}
	a, ok := roh.(antwort)
	if !ok {
		t.Fatalf("Antwort hat Typ %T", roh)
	}
	return a
}

func TestRouten(t *testing.T) {
	f := &fake{}
	h := Serve(func() Modul { return f })

	for _, fall := range []struct {
		methode, pfad string
		status        int
		state         string
	}{
		{"GET", "/status", 200, "paired"},
		{"POST", "/koppeln", 200, "waiting"},
		{"POST", "/trennen", 200, "unpaired"},
	} {
		a := rufe(t, h, fall.methode, fall.pfad)
		var st abgleich.Status
		if a.Status != fall.status || json.Unmarshal(a.Body, &st) != nil || st.State != fall.state {
			t.Errorf("%s %s: %d %s", fall.methode, fall.pfad, a.Status, a.Body)
		}
		if a.Headers["Content-Type"][0] != "application/json" {
			t.Errorf("Content-Type: %v", a.Headers)
		}
	}
	if len(f.aufrufe) != 3 {
		t.Errorf("Aufrufe: %v", f.aufrufe)
	}

	// Falsche Methode ändert nichts.
	if a := rufe(t, h, "GET", "/koppeln"); a.Status != 405 {
		t.Errorf("GET /koppeln: %d", a.Status)
	}
	if a := rufe(t, h, "POST", "/status"); a.Status != 405 {
		t.Errorf("POST /status: %d", a.Status)
	}
	if a := rufe(t, h, "GET", "/plaetze/setzen"); a.Status != 405 {
		t.Errorf("GET /plaetze/setzen: %d", a.Status)
	}
	if a := rufe(t, h, "GET", "/gibt-es-nicht"); a.Status != 404 {
		t.Errorf("unbekannt: %d", a.Status)
	}
	if len(f.aufrufe) != 3 {
		t.Errorf("Aufrufe nach Fehlversuchen: %v", f.aufrufe)
	}
}

func TestVorKonfigurationDreiNullDrei(t *testing.T) {
	h := Serve(func() Modul { return nil })
	if a := rufe(t, h, "GET", "/status"); a.Status != 503 {
		t.Errorf("Status %d", a.Status)
	}
}

func TestKaputteAnfrage(t *testing.T) {
	h := Serve(func() Modul { return &fake{} })
	_, err := h(context.Background(), json.RawMessage(`[]`))
	var rpc *wire.RPCError
	if !errors.As(err, &rpc) || rpc.Code != wire.CodeInvalidParams {
		t.Errorf("Fehler: %v", err)
	}
}

func TestOpenAPIBeschreibtJedeRoute(t *testing.T) {
	var version struct {
		OpenAPI string `json:"openapi"`
	}
	var doc struct {
		Paths map[string]map[string]map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(OpenAPI(), &version); err != nil || version.OpenAPI != "3.1.0" {
		t.Fatalf("openapi = %q, %v", version.OpenAPI, err)
	}
	if err := json.Unmarshal(OpenAPI(), &doc); err != nil {
		t.Fatal(err)
	}
	erwartet := []struct{ pfad, methode string }{
		{"/status", "get"},
		{"/koppeln", "post"},
		{"/trennen", "post"},
		{"/konto", "get"},
		{"/spulen", "get"},
		{"/plaetze", "get"},
		{"/plaetze/setzen", "post"},
		{"/plaetze/leeren", "post"},
		{"/jobs", "get"},
		{"/materials", "get"},
		{"/uebernahme", "post"},
		{"/spulen/neu", "post"},
		{"/karte", "get"},
		{"/wartung", "get"},
		{"/wartung/erledigt", "post"},
		{"/wartung/rueckgaengig", "post"},
	}
	for _, e := range erwartet {
		pfad, methode := e.pfad, e.methode
		op := doc.Paths[pfad][methode]
		if op == nil {
			t.Errorf("%s %s fehlt in der Beschreibung", methode, pfad)
			continue
		}
		for _, feld := range []string{"operationId", "summary", "description"} {
			if s, _ := op[feld].(string); s == "" {
				t.Errorf("%s %s: %s fehlt", methode, pfad, feld)
			}
		}
		// Jede beschriebene Route wird auch bedient.
		if a := rufe(t, Serve(func() Modul { return &fake{} }), "DELETE", pfad); a.Status != 405 {
			t.Errorf("%s: bedient mit %d statt 405 für DELETE", pfad, a.Status)
		}
	}
	if len(doc.Paths) != len(erwartet) {
		t.Errorf("%d Pfade beschrieben, %d bedient", len(doc.Paths), len(erwartet))
	}
}

func zahl(n int) *int { return &n }

func text(s string) *string { return &s }

func TestKontoUndSpulenWerdenGemerkt(t *testing.T) {
	f := &fake{
		konto:  spooly.Konto{EmailHint: "to•••••@gmail.com", Plan: "trial"},
		spulen: []spooly.Spule{{ID: "a", Number: zahl(48), Title: "Prusament PLA Galaxy Black", Material: text("PLA"), ColorHex: text("#2B2A33")}},
	}
	h := Serve(func() Modul { return f })

	var k struct {
		Plan      string `json:"plan"`
		EmailHint string `json:"email_hint"`
	}
	for range 2 {
		if a := rufe(t, h, "GET", "/konto"); a.Status != 200 || json.Unmarshal(a.Body, &k) != nil || k.Plan != "trial" || k.EmailHint != "to•••••@gmail.com" {
			t.Errorf("konto: %d %s", a.Status, a.Body)
		}
	}
	if n := countOf(f.aufrufe, "konto"); n != 1 {
		t.Errorf("Konto %d mal gefragt, erwartet einmal", n)
	}
	for range 3 {
		a := rufe(t, h, "GET", "/spulen")
		var s struct {
			Spools []spuleAnsicht
		}
		if a.Status != 200 || json.Unmarshal(a.Body, &s) != nil || len(s.Spools) != 1 || s.Spools[0].Title != "Prusament PLA Galaxy Black" || s.Spools[0].Color != "#2B2A33" {
			t.Fatalf("spulen: %d %s", a.Status, a.Body)
		}
	}
	if n := countOf(f.aufrufe, "spulen"); n != 1 {
		t.Errorf("Spooly %d mal gefragt, erwartet einmal", n)
	}
}

func geraet(name string, anzahl int) abgleich.GeraetInfo {
	g := abgleich.GeraetInfo{ID: "id-" + name, Key: "key-" + name, Name: name, Online: true, State: "ready"}
	for i := 1; i <= anzahl; i++ {
		g.Slots = append(g.Slots, abgleich.PlatzInfo{Nr: i, Tool: "0." + string(rune('0'+i)), Present: true, Material: "PLA"})
	}
	return g
}

func TestPlaetzeKommenVonSpooly(t *testing.T) {
	f := &fake{
		geraete: []abgleich.GeraetInfo{geraet("MK4S", 3), geraet("Core One", 2), geraet("Neu", 1), geraet("Doppel", 1)},
		plaetze: map[string]spooly.Plaetze{
			"key-MK4S": {Autopilot: true, Slots: []spooly.Platz{
				{Platz: 3, SlotID: "s3", Zustand: "leer"},
				{Platz: 1, SlotID: "s1", Zustand: "zugeordnet", Spool: &spooly.PlatzSpule{ID: "sp48", Number: zahl(48), Title: "Galaxy", Material: text("PLA"), ColorHex: text("#111111")}},
				{Platz: 2, SlotID: "s2", Zustand: "leer"},
			}},
			"key-Core One": {Autopilot: false},

			// "Neu" kennt Spooly noch nicht, "Doppel" trägt den Namen von MK4S.
			"key-Doppel": {Autopilot: true, Slots: []spooly.Platz{{Platz: 1, SlotID: "d1", Zustand: "leer"}}},
		},
	}
	f.geraete[3].Name = "MK4S"
	h := Serve(func() Modul { return f })
	a := rufe(t, h, "GET", "/plaetze")
	var r struct {
		Spooly   string
		Printers []druckerAnsicht
	}
	if a.Status != 200 || json.Unmarshal(a.Body, &r) != nil || r.Spooly != "ok" || len(r.Printers) != 4 {
		t.Fatalf("plaetze: %d %s", a.Status, a.Body)
	}
	mk := r.Printers[0]
	if !mk.Linked || mk.Slots[0].SlotID != "s1" || mk.Slots[1].SlotID != "s2" || mk.Slots[2].SlotID != "s3" {
		t.Errorf("Plätze nach Nummer: %+v", mk.Slots)
	}
	if sp := mk.Slots[0].Spool; sp == nil || sp.Number == nil || *sp.Number != 48 || sp.Color != "#111111" || sp.Material != "PLA" {
		t.Errorf("Spule im ersten Platz: %+v", mk.Slots[0].Spool)
	}
	if mk.Slots[1].Spool != nil {
		t.Errorf("leerer Platz mit Spule: %+v", mk.Slots[1])
	}
	if co := r.Printers[1]; co.Linked || co.Slots[0].SlotID != "" || co.Slots[1].Spool != nil {
		t.Errorf("ohne Autopilot nur lesend: %+v", co)
	}
	if neu := r.Printers[2]; neu.Linked || neu.Slots[0].SlotID != "" {
		t.Errorf("unbekannter Drucker: %+v", neu)
	}
	// Gleiche Namen stören nicht mehr, die Zuordnung läuft über den Schlüssel.
	if dop := r.Printers[3]; !dop.Linked || dop.Slots[0].SlotID != "d1" {
		t.Errorf("gleicher Name: %+v", dop)
	}
	if n := countOf(f.aufrufe, "plaetze"); n != 4 {
		t.Errorf("Spooly %d mal nach Plätzen gefragt, erwartet 4", n)
	}
}

func TestPlaetzeOhneKopplungOderBeiFehler(t *testing.T) {
	f := &fake{geraete: []abgleich.GeraetInfo{geraet("MK4S", 2)}, state: "unpaired"}
	h := Serve(func() Modul { return f })
	var r struct {
		Spooly   string
		Printers []druckerAnsicht
	}
	a := rufe(t, h, "GET", "/plaetze")
	if json.Unmarshal(a.Body, &r) != nil || r.Spooly != "unpaired" || len(r.Printers) != 1 || len(r.Printers[0].Slots) != 2 {
		t.Errorf("ungekoppelt: %s", a.Body)
	}
	for _, fall := range []struct {
		fehler   error
		erwartet string
	}{
		{&spooly.APIFehler{Status: 403, Code: "feature_disabled"}, "not_enabled"},
		{spooly.ErrNeuVerbinden, "reconnect"},
		{errors.New("netz"), "unreachable"},
	} {
		g := &fake{geraete: f.geraete, fehler: fall.fehler}
		a := rufe(t, Serve(func() Modul { return g }), "GET", "/plaetze")
		if json.Unmarshal(a.Body, &r) != nil || r.Spooly != fall.erwartet {
			t.Errorf("%v: %s", fall.fehler, a.Body)
		}
	}
}

func TestSetzenReichtFehlerWeiterUndLeertDenSpeicher(t *testing.T) {
	f := &fake{plaetze: map[string]spooly.Plaetze{"key-MK4S": {Autopilot: true, Slots: []spooly.Platz{{Platz: 1, SlotID: "s1"}}}}, geraete: []abgleich.GeraetInfo{geraet("MK4S", 1)}}
	h := Serve(func() Modul { return f })
	rufe(t, h, "GET", "/plaetze")
	rufe(t, h, "GET", "/plaetze")
	if a := rufe(t, h, "POST", "/plaetze/setzen", "", `{"slot_id":"s1","spool_id":"sp1"}`); a.Status != 200 {
		t.Fatalf("setzen: %d %s", a.Status, a.Body)
	}
	rufe(t, h, "GET", "/plaetze")
	if n := countOf(f.aufrufe, "plaetze"); n != 2 {
		t.Errorf("Plätze %d mal gelesen, erwartet 2 (vorher, nach dem Ändern)", n)
	}

	f.fehler = &spooly.APIFehler{Status: 409, Code: "andere_farbe", Message: "Der Drucker meldet Rot."}
	a := rufe(t, h, "POST", "/plaetze/setzen", "", `{"slot_id":"s1","spool_id":"sp1"}`)
	var p struct {
		Code, Detail string
		Status       int
	}
	if a.Status != 409 || json.Unmarshal(a.Body, &p) != nil || p.Code != "andere_farbe" || p.Status != 409 || p.Detail != "Der Drucker meldet Rot." {
		t.Errorf("andere_farbe: %d %s", a.Status, a.Body)
	}
	// Mit Bestätigung geht es durch.
	if a := rufe(t, h, "POST", "/plaetze/setzen", "", `{"slot_id":"s1","spool_id":"sp1","confirm_color":true}`); a.Status != 200 {
		t.Errorf("mit confirm_color: %d", a.Status)
	}

	// Ein 401 von Spooly wird nie als 401 weitergegeben, Connect läse darin das Ende der Sitzung.
	f.fehler = &spooly.APIFehler{Status: 401}
	if a := rufe(t, h, "POST", "/plaetze/leeren", "", `{"slot_id":"s1"}`); a.Status != http.StatusConflict {
		t.Errorf("401: %d", a.Status)
	}
	f.fehler = &spooly.APIFehler{Status: 500, Message: "kaputt"}
	if a := rufe(t, h, "POST", "/plaetze/leeren", "", `{"slot_id":"s1"}`); a.Status != http.StatusBadGateway {
		t.Errorf("500: %d", a.Status)
	}
	if a := rufe(t, h, "POST", "/plaetze/leeren", "", `{}`); a.Status != 400 {
		t.Errorf("ohne slot_id: %d", a.Status)
	}
	if a := rufe(t, h, "POST", "/plaetze/setzen", "", `kaputt`); a.Status != 400 {
		t.Errorf("kaputter Körper: %d", a.Status)
	}
}

func TestJobs(t *testing.T) {
	f := &fake{
		geraete: []abgleich.GeraetInfo{geraet("Core One", 1), geraet("MK4S", 1)},
		plaetze: map[string]spooly.Plaetze{
			"key-Core One": {Autopilot: true, Slots: []spooly.Platz{{Platz: 1, SlotID: "s1", Spool: &spooly.PlatzSpule{ID: "sp48", Number: zahl(48), Title: "Galaxy", ColorHex: text("#2B2A33")}}}},
		},
		spulen: []spooly.Spule{{ID: "sp48", Number: zahl(48), Title: "Galaxy", ColorHex: text("#2B2A33")}},
		jobs:   map[string]abgleich.JobInfo{"laeuft": {DeviceID: "id-Core One", Grams: 4.1, Slot: 1}},
		auftraege: map[string][]spooly.JobDruck{
			"key-Core One": {
				{JobID: "gemessen", PrintID: "p1", Status: "success", Grams: 9.8, Gemessen: true, Spools: []spooly.DruckSpule{{ID: text("sp48"), Number: zahl(48), Title: "Galaxy", Grams: 9.8}}},
				{JobID: "geplant", PrintID: "p2", Status: "success", Grams: 15, Spools: []spooly.DruckSpule{{ID: text("sp48"), Number: zahl(48), Title: "Galaxy", Grams: 15}}},
				{JobID: "offen", PrintID: "p3", Status: "success", Offen: true},
				{JobID: "nichtgefragt", PrintID: "p4", Status: "success", Grams: 1, Spools: []spooly.DruckSpule{{Title: "x", Grams: 1}}},
			},
		},
	}
	h := Serve(func() Modul { return f })
	a := rufe(t, h, "GET", "/jobs", "ids=gemessen,geplant,offen,laeuft,unbekannt")
	var r struct {
		Jobs map[string]jobAnsicht
	}
	if a.Status != 200 || json.Unmarshal(a.Body, &r) != nil || len(r.Jobs) != 5 {
		t.Fatalf("jobs: %d %s", a.Status, a.Body)
	}
	if j := r.Jobs["gemessen"]; j.State != "measured" || j.Grams != 9.8 || len(j.Spools) != 1 || j.Spools[0].Color != "#2B2A33" {
		t.Errorf("gemessen: %+v", j)
	}
	if j := r.Jobs["geplant"]; j.State != "estimated" || j.Grams != 15 {
		t.Errorf("geplant: %+v", j)
	}
	if j := r.Jobs["offen"]; j.State != "open" || len(j.Spools) != 0 {
		t.Errorf("offen: %+v", j)
	}
	if j := r.Jobs["unbekannt"]; j.State != "unknown" {
		t.Errorf("unbekannt: %+v", j)
	}
	if j := r.Jobs["laeuft"]; j.State != "running" || j.Grams != 4.1 || len(j.Spools) != 1 || j.Spools[0].Number == nil || *j.Spools[0].Number != 48 {
		t.Errorf("läuft: %+v", j)
	}
	// Jeder Drucker wird gefragt, aber nur nach dem, was nicht läuft.
	if countOf(f.aufrufe, "auftraege:key-Core One:gemessen,geplant,offen,unbekannt") != 1 || countOf(f.aufrufe, "auftraege:key-MK4S:gemessen,geplant,offen,unbekannt") != 1 {
		t.Errorf("Anfragen: %v", f.aufrufe)
	}

	// Ohne Kopplung und bei Fehlern bleibt alles unbekannt.
	f.state = "unpaired"
	if a := rufe(t, h, "GET", "/jobs", "ids=gemessen"); json.Unmarshal(a.Body, &r) != nil || r.Jobs["gemessen"].State != "unknown" {
		t.Errorf("ungekoppelt: %s", a.Body)
	}
	g := &fake{geraete: f.geraete, fehler: errors.New("netz")}
	if a := rufe(t, Serve(func() Modul { return g }), "GET", "/jobs", "ids=gemessen"); a.Status != 200 || json.Unmarshal(a.Body, &r) != nil || r.Jobs["gemessen"].State != "unknown" {
		t.Errorf("Fehler: %d %s", a.Status, a.Body)
	}
}

func countOf(liste []string, s string) int {
	n := 0
	for _, x := range liste {
		if x == s {
			n++
		}
	}
	return n
}

func TestZuletztGenutzteSpulen(t *testing.T) {
	f := &fake{drucke: []spooly.Druck{
		{ID: "1", FinishedAt: text("2026-12-14T08:00:00Z"), Spools: []spooly.DruckSpule{{ID: text("alt"), Title: "a"}}},
		{ID: "2", FinishedAt: text("2026-12-14T10:00:00Z"), Spools: []spooly.DruckSpule{{ID: text("neu"), Title: "n"}, {ID: text("neu"), Title: "n"}}},
		{ID: "3", FinishedAt: text("2026-12-14T09:00:00Z"), Spools: []spooly.DruckSpule{{ID: text("mitte"), Title: "m"}}},
	}}
	a := rufe(t, Serve(func() Modul { return f }), "GET", "/spulen")
	var r struct {
		Recent []string
	}
	if json.Unmarshal(a.Body, &r) != nil || len(r.Recent) != 3 || r.Recent[0] != "neu" || r.Recent[1] != "mitte" || r.Recent[2] != "alt" {
		t.Errorf("zuletzt: %s", a.Body)
	}
}

func TestLimitFehlerBleibtErhalten(t *testing.T) {
	f := &fake{bestand: materials.Bestand{Spulen: []materials.Spule{{MaterialsID: "a"}}}, fehler: &spooly.APIFehler{Status: 403, Code: "FILAMENT_LIMIT_REACHED", Message: "Limit"}}
	a := rufe(t, Serve(func() Modul { return f }), "POST", "/uebernahme", "", `{}`)
	var p struct{ Code string }
	if a.Status != 403 || json.Unmarshal(a.Body, &p) != nil || p.Code != "FILAMENT_LIMIT_REACHED" {
		t.Errorf("Limit: %d %s", a.Status, a.Body)
	}
}

func TestMaterialsUndUebernahme(t *testing.T) {
	f := &fake{bestand: materials.Bestand{Spulen: []materials.Spule{{MaterialsID: "a", Name: "A"}, {MaterialsID: "b", Name: "B"}}}}
	h := Serve(func() Modul { return f })

	a := rufe(t, h, "GET", "/materials")
	var m struct {
		Available bool
		Spools    []materials.Spule
	}
	if a.Status != 200 || json.Unmarshal(a.Body, &m) != nil || !m.Available || len(m.Spools) != 2 {
		t.Fatalf("materials: %d %s", a.Status, a.Body)
	}

	a = rufe(t, h, "POST", "/uebernahme", "", `{"dry_run":true,"only_fitting":true,"ids":["b"]}`)
	var u uebernahmeAntwort
	if a.Status != 200 || json.Unmarshal(a.Body, &u) != nil || u.Found != 2 || u.Fit != 1 {
		t.Fatalf("übernahme: %d %s", a.Status, a.Body)
	}
	sp, _ := f.uebernommen.Spools.([]materials.Spule)
	if !f.uebernommen.DryRun || !f.uebernommen.NurWasPasst || len(sp) != 1 || sp[0].MaterialsID != "b" {
		t.Errorf("an Spooly gegangen: %+v", f.uebernommen)
	}

	// Ohne ids gehen alle.
	rufe(t, h, "POST", "/uebernahme", "", `{}`)
	if sp, _ := f.uebernommen.Spools.([]materials.Spule); len(sp) != 2 || f.uebernommen.DryRun {
		t.Errorf("ohne ids: %+v", f.uebernommen)
	}

	// Ohne Materials gibt es einen ruhigen Hinweis, keinen Fehler.
	f.matFehl = materials.ErrNichtDa
	a = rufe(t, h, "GET", "/materials")
	if a.Status != 200 || json.Unmarshal(a.Body, &m) != nil || m.Available {
		t.Errorf("ohne Materials: %d %s", a.Status, a.Body)
	}
	if a := rufe(t, h, "POST", "/uebernahme", "", `{}`); a.Status != 404 {
		t.Errorf("Übernahme ohne Materials: %d", a.Status)
	}
}

func TestSpuleNeuLegtAnUndSetztEin(t *testing.T) {
	f := &fake{}
	h := Serve(func() Modul { return f })

	a := rufe(t, h, "POST", "/spulen/neu", "", `{"slot_id":"s3","name":" Galaxy ","material":"PLA","color":"#C0172F","remaining_g":250}`)
	var r struct {
		ChangeID int    `json:"change_id"`
		Assigned bool   `json:"assigned"`
		SpoolID  string `json:"spool_id"`
		Number   int    `json:"number"`
	}
	if a.Status != 200 || json.Unmarshal(a.Body, &r) != nil || r.ChangeID != 5 || !r.Assigned || r.SpoolID != "neu1" || r.Number != 77 {
		t.Fatalf("neu: %d %s", a.Status, a.Body)
	}
	if len(f.angelegt) != 1 || f.angelegt[0].Name != "Galaxy" || f.angelegt[0].SpoolSizeGrams != 1000 || f.angelegt[0].RemainingGrams != 250 || f.angelegt[0].ColorHex != "#C0172F" {
		t.Errorf("angelegt: %+v", f.angelegt)
	}
	if len(f.gesetzt) != 1 || f.gesetzt[0] != "s3=neu1" {
		t.Errorf("gesetzt: %v", f.gesetzt)
	}

	// Ohne Platz bleibt es beim Anlegen, mehr als 1000 g ergibt eine größere Spule.
	rufe(t, h, "POST", "/spulen/neu", "", `{"material":"PETG","color":"#2A7BD0","remaining_g":1200}`)
	if len(f.angelegt) != 2 || f.angelegt[1].SpoolSizeGrams != 1250 || len(f.gesetzt) != 1 {
		t.Errorf("ohne Platz: %+v %v", f.angelegt, f.gesetzt)
	}

	for _, body := range []string{`{"color":"#C0172F","remaining_g":5}`, `{"material":"PLA","color":"rot","remaining_g":5}`, `{"material":"PLA","color":"#C0172F","remaining_g":0}`, `{"material":"PLA","color":"#C0172F","remaining_g":5001}`, `kaputt`} {
		if a := rufe(t, h, "POST", "/spulen/neu", "", body); a.Status != 400 {
			t.Errorf("%s: %d", body, a.Status)
		}
	}
	if len(f.angelegt) != 2 {
		t.Errorf("zu viel angelegt: %d", len(f.angelegt))
	}
}

func TestSpuleNeuGratisLimit(t *testing.T) {
	f := &fake{fehler: &spooly.APIFehler{Status: 403, Code: "FILAMENT_LIMIT_REACHED", Message: "voll", Limit: 20, Aktuell: 20}}
	a := rufe(t, Serve(func() Modul { return f }), "POST", "/spulen/neu", "", `{"material":"PLA","color":"#C0172F","remaining_g":250}`)
	var p struct {
		Code   string
		Params struct{ Limit, Current int }
	}
	if a.Status != 403 || json.Unmarshal(a.Body, &p) != nil || p.Code != "FILAMENT_LIMIT_REACHED" || p.Params.Limit != 20 || p.Params.Current != 20 {
		t.Errorf("Limit: %d %s", a.Status, a.Body)
	}
}

func TestKarteZeigtDieKnappstenUndDenMonat(t *testing.T) {
	spule := func(id string, nr int, rest float64, stufe *string) spooly.Spule {
		voll := 1000.0
		return spooly.Spule{ID: id, Number: zahl(nr), Title: id, RemainingGrams: &rest, SpoolSizeGrams: &voll, FillLevel: stufe}
	}
	f := &fake{
		spulen: []spooly.Spule{
			spule("a", 1, 180, text("low")),
			spule("b", 2, 900, nil),
			spule("c", 3, 40, text("crit")),
			spule("d", 4, 190, text("low")),
			spule("e", 5, 150, text("low")),
		},
		statistik: spooly.Statistik{Currency: "EUR", Grams: 2140, FilamentCost: 61.8},
	}
	h := Serve(func() Modul { return f })
	a := rufe(t, h, "GET", "/karte")
	var r struct {
		Spooly   string
		Low      []karteSpule
		LowCount int `json:"low_count"`
		Month    *karteMonat
	}
	if a.Status != 200 || json.Unmarshal(a.Body, &r) != nil || r.Spooly != "ok" || r.LowCount != 4 || len(r.Low) != 3 {
		t.Fatalf("karte: %d %s", a.Status, a.Body)
	}
	if r.Low[0].ID != "c" || r.Low[1].ID != "e" || r.Low[2].ID != "a" {
		t.Errorf("Reihenfolge: %s", a.Body)
	}
	if r.Month == nil || r.Month.Grams != 2140 || r.Month.Cost == nil || *r.Month.Cost != 61.8 || r.Month.Currency != "EUR" {
		t.Errorf("Monat: %+v", r.Month)
	}

	// Ohne Kopplung und bei Fehlern kommt eine leere Karte, keine Fehlermeldung.
	f.state = "unpaired"
	if a := rufe(t, h, "GET", "/karte"); json.Unmarshal(a.Body, &r) != nil || r.Spooly != "unpaired" || r.LowCount != 0 || r.Month != nil {
		t.Errorf("ungekoppelt: %s", a.Body)
	}
	g := &fake{fehler: errors.New("netz")}
	if a := rufe(t, Serve(func() Modul { return g }), "GET", "/karte"); a.Status != 200 || json.Unmarshal(a.Body, &r) != nil || r.Spooly != "unreachable" || len(r.Low) != 0 {
		t.Errorf("Fehler: %d %s", a.Status, a.Body)
	}
}

func TestWartungJeDruckerUndErledigtMitRueckgaengig(t *testing.T) {
	spaeter := "2099-01-01T00:00:00+00:00"
	f := &fake{
		geraete: []abgleich.GeraetInfo{geraet("MK4S", 1), geraet("Core One", 1)},
		plaetze: map[string]spooly.Plaetze{
			"key-MK4S":     {PrinterID: "lan_1", Autopilot: true},
			"key-Core One": {PrinterID: "lan_2", Autopilot: true},
		},
		wartung: spooly.Wartung{
			Printers: []spooly.WartungDrucker{{PrinterID: "lan_1", Hours: 214.5, HoursConfirmed: true}},
			Tasks: []spooly.WartungAufgabe{
				{ID: "t-ok", PrinterID: "lan_1", Name: "Stangen", Status: "ok", Metric: "hours", Interval: 300, Remaining: 140},
				{ID: "t-due", PrinterID: "lan_1", Name: "Riemen", Status: "due", Metric: "hours", Interval: 500, Remaining: -6},
				{ID: "t-soon", PrinterID: "lan_1", Name: "Düse", Status: "soon", Metric: "hours", Interval: 250, Remaining: 12},
				{ID: "t-pause", PrinterID: "lan_1", Name: "Lüfter", Status: "due", Metric: "hours", Interval: 400, Remaining: -1, SnoozedUntil: &spaeter},
				{ID: "t-fremd", PrinterID: "lan_3", Name: "Anderer", Status: "due", Metric: "hours", Interval: 1, Remaining: -1},
			},
		},
	}
	h := Serve(func() Modul { return f })
	a := rufe(t, h, "GET", "/wartung")
	var r struct {
		Spooly   string
		Printers map[string]wartungDrucker
	}
	if a.Status != 200 || json.Unmarshal(a.Body, &r) != nil || r.Spooly != "ok" || len(r.Printers) != 2 {
		t.Fatalf("wartung: %d %s", a.Status, a.Body)
	}
	mk := r.Printers["id-MK4S"]
	if !mk.HasPlan || mk.Hours != 214.5 || !mk.HoursConfirmed || len(mk.Tasks) != 3 || mk.Tasks[0].ID != "t-due" || mk.Tasks[1].ID != "t-soon" || mk.Tasks[2].ID != "t-ok" {
		t.Errorf("MK4S: %+v", mk)
	}
	if co := r.Printers["id-Core One"]; co.HasPlan || len(co.Tasks) != 0 {
		t.Errorf("Core One ohne Plan: %+v", co)
	}

	var e struct {
		ChangeID int `json:"change_id"`
	}
	if a := rufe(t, h, "POST", "/wartung/erledigt", "", `{"task_id":"t-due"}`); a.Status != 200 || json.Unmarshal(a.Body, &e) != nil || e.ChangeID != 9 || len(f.erledigt) != 1 || f.erledigt[0] != "t-due" {
		t.Errorf("erledigt: %d %s %v", a.Status, a.Body, f.erledigt)
	}
	if a := rufe(t, h, "POST", "/wartung/rueckgaengig", "", `{"change_id":9}`); a.Status != 200 || len(f.zurueck) != 1 || f.zurueck[0] != 9 {
		t.Errorf("rückgängig: %d %s %v", a.Status, a.Body, f.zurueck)
	}
	// Nach den Änderungen wird das Wartungsbuch neu gelesen.
	rufe(t, h, "GET", "/wartung")
	if n := countOf(f.aufrufe, "wartung"); n != 2 {
		t.Errorf("Wartungsbuch %d mal gelesen, erwartet 2 (vorher, nachher)", n)
	}

	for _, fall := range []struct{ pfad, body string }{{"/wartung/erledigt", `{}`}, {"/wartung/rueckgaengig", `{}`}, {"/wartung/erledigt", `kaputt`}} {
		if a := rufe(t, h, "POST", fall.pfad, "", fall.body); a.Status != 400 {
			t.Errorf("%s %s: %d", fall.pfad, fall.body, a.Status)
		}
	}
	f.fehler = &spooly.APIFehler{Status: 409, Code: "not_undoable", Message: "Nicht mehr rückgängig."}
	if a := rufe(t, h, "POST", "/wartung/rueckgaengig", "", `{"change_id":9}`); a.Status != 409 {
		t.Errorf("not_undoable: %d %s", a.Status, a.Body)
	}
}

func TestJobsTragenKostenUndDruckerUndMaterial(t *testing.T) {
	kosten := 0.42
	f := &fake{
		geraete: []abgleich.GeraetInfo{geraet("Core One", 1)},
		spulen:  []spooly.Spule{{ID: "sp48", Number: zahl(48), Title: "Galaxy", Material: text("PLA"), ColorHex: text("#2B2A33")}},
		auftraege: map[string][]spooly.JobDruck{
			"key-Core One": {
				{JobID: "pro", PrintID: "p1", Status: "success", Grams: 9.8, Gemessen: true, Cost: &kosten, Currency: "EUR", Spools: []spooly.DruckSpule{{ID: text("sp48"), Number: zahl(48), Title: "Galaxy", Grams: 9.8, Cost: &kosten}}},
				{JobID: "gratis", PrintID: "p2", Status: "success", Grams: 9.8, Gemessen: true, Currency: "EUR", Spools: []spooly.DruckSpule{{ID: text("sp48"), Number: zahl(48), Title: "Galaxy", Grams: 9.8}}},
			},
		},
	}
	a := rufe(t, Serve(func() Modul { return f }), "GET", "/jobs", "ids=pro,gratis")
	var r struct {
		Jobs map[string]jobAnsicht
	}
	if a.Status != 200 || json.Unmarshal(a.Body, &r) != nil {
		t.Fatalf("jobs: %d %s", a.Status, a.Body)
	}
	if j := r.Jobs["pro"]; j.Cost == nil || *j.Cost != 0.42 || j.Currency != "EUR" || j.DeviceID != "id-Core One" || j.PrintID != "p1" || len(j.Spools) != 1 || j.Spools[0].Cost == nil || j.Spools[0].Material != "PLA" {
		t.Errorf("pro: %+v", j)
	}
	if j := r.Jobs["gratis"]; j.Cost != nil || j.Spools[0].Cost != nil || j.Currency != "EUR" {
		t.Errorf("gratis: %+v", j)
	}
}
