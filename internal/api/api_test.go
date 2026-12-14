package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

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
	slots       []spooly.Slot
	drucke      []spooly.Druck
	bestand     materials.Bestand
	matFehl     error
	fehler      error
	gesetzt     []string
	uebernommen spooly.UebernahmeAnfrage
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

func (f *fake) Ich(context.Context) (spooly.Ich, error) {
	f.aufrufe = append(f.aufrufe, "ich")
	return spooly.Ich{Account: "free"}, f.fehler
}

func (f *fake) Spulen(context.Context) ([]spooly.Spule, error) {
	f.aufrufe = append(f.aufrufe, "spulen")
	return f.spulen, f.fehler
}

func (f *fake) Slots(context.Context) ([]spooly.Slot, error) {
	f.aufrufe = append(f.aufrufe, "slots")
	return f.slots, f.fehler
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
	f := &fake{spulen: []spooly.Spule{{ID: "a", Number: zahl(48), Title: "Prusament PLA Galaxy Black", Material: text("PLA"), ColorHex: text("#2B2A33")}}}
	h := Serve(func() Modul { return f })

	var k struct{ Plan string }
	if a := rufe(t, h, "GET", "/konto"); a.Status != 200 || json.Unmarshal(a.Body, &k) != nil || k.Plan != "free" {
		t.Errorf("konto: %d %s", a.Status, a.Body)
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

func TestPlaetzeVerknuepfen(t *testing.T) {
	f := &fake{
		geraete: []abgleich.GeraetInfo{geraet("MK4S", 3), geraet("Core One", 1)},
		slots: []spooly.Slot{
			{Printer: "MK4S", Slot: "1-3", SlotID: text("s3")},
			{Printer: "MK4S", Slot: "1-1", SlotID: text("s1"), Spool: &spooly.SlotSpule{ID: "sp48", Number: zahl(48), Title: "Galaxy", ColorHex: text("#111111")}},
			{Printer: "MK4S", Slot: "1-2", SlotID: text("s2")},
			{Printer: "Core One", Slot: "1-1", SlotID: text("c1")},
			{Printer: "Anderer", Slot: "1-1", SlotID: text("x")},
		},
	}
	h := Serve(func() Modul { return f })
	a := rufe(t, h, "GET", "/plaetze")
	var r struct {
		Spooly   string
		Printers []druckerAnsicht
	}
	if a.Status != 200 || json.Unmarshal(a.Body, &r) != nil || r.Spooly != "ok" || len(r.Printers) != 2 {
		t.Fatalf("plaetze: %d %s", a.Status, a.Body)
	}
	mk := r.Printers[0]
	if !mk.Linked || mk.Slots[0].SlotID != "s1" || mk.Slots[1].SlotID != "s2" || mk.Slots[2].SlotID != "s3" {
		t.Errorf("Reihenfolge nach Bezeichnung: %+v", mk.Slots)
	}
	if sp := mk.Slots[0].Spool; sp == nil || sp.Number == nil || *sp.Number != 48 || sp.Color != "#111111" {
		t.Errorf("Spule im ersten Slot: %+v", mk.Slots[0].Spool)
	}

	// Anderer Zahl an Slots in Spooly: nichts raten.
	f.geraete = []abgleich.GeraetInfo{geraet("MK4S", 5)}
	h = Serve(func() Modul { return f })
	a = rufe(t, h, "GET", "/plaetze")
	_ = json.Unmarshal(a.Body, &r)
	if r.Printers[0].Linked || r.Printers[0].Slots[0].SlotID != "" {
		t.Errorf("trotz verschiedener Zahl verknüpft: %+v", r.Printers[0])
	}

	// Zwei Drucker mit demselben Namen lassen sich nicht unterscheiden.
	f.geraete = []abgleich.GeraetInfo{geraet("Core One", 1), geraet("Core One", 1)}
	f.geraete[1].ID = "zweiter"
	h = Serve(func() Modul { return f })
	a = rufe(t, h, "GET", "/plaetze")
	_ = json.Unmarshal(a.Body, &r)
	if r.Printers[0].Linked || r.Printers[1].Linked {
		t.Errorf("gleiche Namen verknüpft: %s", a.Body)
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
	f := &fake{slots: []spooly.Slot{{Printer: "MK4S", Slot: "1-1", SlotID: text("s1")}}, geraete: []abgleich.GeraetInfo{geraet("MK4S", 1)}}
	h := Serve(func() Modul { return f })
	rufe(t, h, "GET", "/plaetze")
	rufe(t, h, "GET", "/plaetze")
	if a := rufe(t, h, "POST", "/plaetze/setzen", "", `{"slot_id":"s1","spool_id":"sp1"}`); a.Status != 200 {
		t.Fatalf("setzen: %d %s", a.Status, a.Body)
	}
	rufe(t, h, "GET", "/plaetze")
	if n := countOf(f.aufrufe, "slots"); n != 2 {
		t.Errorf("Slots %d mal gelesen, erwartet 2 (vorher, nach dem Ändern)", n)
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
	ende := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	iso := func(d time.Duration) *string { return text(ende.Add(d).Format(time.RFC3339)) }
	f := &fake{
		geraete: []abgleich.GeraetInfo{geraet("Core One", 1)},
		slots:   []spooly.Slot{{Printer: "Core One", Slot: "1-1", SlotID: text("s1"), Spool: &spooly.SlotSpule{ID: "sp48", Number: zahl(48), Title: "Galaxy"}}},
		spulen:  []spooly.Spule{{ID: "sp48", Number: zahl(48), Title: "Galaxy", ColorHex: text("#2B2A33")}},
		jobs: map[string]abgleich.JobInfo{
			"gemessen": {DeviceID: "id-Core One", Printer: "Core One", File: "a.bgcode", Ended: ende.Unix(), Measured: true},
			"geplant":  {DeviceID: "id-Core One", Printer: "Core One", File: "b.bgcode", Ended: ende.Add(time.Hour).Unix()},
			"offen":    {DeviceID: "id-Core One", Printer: "Core One", File: "c.bgcode", Ended: ende.Add(2 * time.Hour).Unix()},
			"fremd":    {DeviceID: "id-Core One", Printer: "Core One", File: "d.bgcode", Ended: ende.Add(3 * time.Hour).Unix()},
			"laeuft":   {DeviceID: "id-Core One", Printer: "Core One", File: "e.bgcode", Grams: 4.1, Slot: 1},
		},
		drucke: []spooly.Druck{
			{ID: "1", Printer: text("Core One"), FinishedAt: iso(30 * time.Second), Spools: []spooly.DruckSpule{{ID: text("sp48"), Number: zahl(48), Title: "Galaxy", Grams: 9.8}}},
			{ID: "2", Printer: text("Core One"), FinishedAt: iso(time.Hour + time.Minute), Spools: []spooly.DruckSpule{{ID: text("sp48"), Number: zahl(48), Title: "Galaxy", Grams: 15}}},
			{ID: "3", Printer: text("Core One"), FinishedAt: iso(2 * time.Hour)},
			{ID: "4", Printer: text("Anderer"), FinishedAt: iso(3 * time.Hour), Spools: []spooly.DruckSpule{{Title: "x", Grams: 1}}},
		},
	}
	h := Serve(func() Modul { return f })
	a := rufe(t, h, "GET", "/jobs", "ids=gemessen,geplant,offen,fremd,laeuft,unbekannt")
	var r struct {
		Jobs map[string]jobAnsicht
	}
	if a.Status != 200 || json.Unmarshal(a.Body, &r) != nil {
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
	if j := r.Jobs["fremd"]; j.State != "unknown" {
		t.Errorf("anderer Drucker darf nicht passen: %+v", j)
	}
	if j := r.Jobs["unbekannt"]; j.State != "unknown" {
		t.Errorf("unbekannt: %+v", j)
	}
	if j := r.Jobs["laeuft"]; j.State != "running" || j.Grams != 4.1 || len(j.Spools) != 1 || j.Spools[0].Number == nil || *j.Spools[0].Number != 48 {
		t.Errorf("läuft: %+v", j)
	}
	if n := countOf(f.aufrufe, "drucke"); n != 1 {
		t.Errorf("Drucke %d mal gelesen", n)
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
