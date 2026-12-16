package fakespooly_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/blanus-1/spooly-connect/internal/fakespooly"
	"github.com/blanus-1/spooly-connect/internal/spooly"
)

// Der echte Client der Erweiterung gegen den Testserver: Kopplung, Anmelden,
// Stand mit Druck, dann die Wege der Oberfläche.
func TestMitEchtemClient(t *testing.T) {
	var log bytes.Buffer
	srv := httptest.NewServer(fakespooly.New(&log).Handler())
	defer srv.Close()

	ctx, abbruch := context.WithTimeout(context.Background(), 30*time.Second)
	defer abbruch()
	c := spooly.NewClient(srv.URL, t.TempDir(), "test")

	code, err := c.CodeHolen(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Warten(ctx, code); err != nil {
		t.Fatal(err)
	}
	if !c.Gekoppelt() {
		t.Fatal("nicht gekoppelt")
	}

	key := strings.Repeat("ab", 16)
	if a, err := c.DruckerAnmelden(ctx, spooly.Drucker{Key: key, Name: "Core One", Firmware: "8.0.2", Model: "COREONE", Serial: "SIM0001"}); err != nil || a.Status != "neu" {
		t.Fatalf("anmelden: %+v, %v", a, err)
	}
	stand := spooly.Stand{HeadsState: []spooly.Kopf{{Type: "PLA", Exist: true, TagUID: "tag-1"}}}
	stand.Jobs = []spooly.Auftrag{{JobID: "j1", Filename: "tangle.bgcode", Status: "completed", StartTime: 1765700000, EndTime: 1765706000, Gemessen: []spooly.Gemessen{{Platz: 1, Gramm: 36.2, Quelle: "tag"}}}}
	if a, err := c.StandMelden(ctx, key, stand); err != nil || !a.OK || a.New != 1 {
		t.Fatalf("stand: %+v, %v", a, err)
	}
	// dieselbe Meldung noch einmal: nichts Neues
	if a, err := c.StandMelden(ctx, key, stand); err != nil || a.New != 0 {
		t.Fatalf("stand wiederholt: %+v, %v", a, err)
	}

	p, err := c.Plaetze(ctx, key)
	if err != nil || !p.Autopilot || len(p.Slots) != 1 || p.Slots[0].Spool == nil || *p.Slots[0].Quelle != "nfc" {
		t.Fatalf("plätze: %+v, %v", p, err)
	}
	slot := p.Slots[0].SlotID
	if err := c.SlotLeeren(ctx, slot); err != nil {
		t.Fatal(err)
	}
	if err := c.SlotZuordnen(ctx, slot, "sp_51", false); err != nil {
		t.Fatal(err)
	}

	d, err := c.Auftraege(ctx, key, []string{"j1", "unbekannt"})
	if err != nil || len(d) != 1 || !d[0].Gemessen || d[0].Status != "success" || d[0].Spools[0].Title == "" {
		t.Fatalf("aufträge: %+v, %v", d, err)
	}
	if k, err := c.Konto(ctx); err != nil || k.Plan == "" {
		t.Fatalf("konto: %+v, %v", k, err)
	}
	if sp, err := c.Spulen(ctx); err != nil || len(sp) != 5 {
		t.Fatalf("spulen: %v, %v", sp, err)
	}
	if dr, err := c.Drucke(ctx, 5); err != nil || len(dr) != 1 {
		t.Fatalf("drucke: %v, %v", dr, err)
	}
	if err := c.DruckerEntfernen(ctx, key); err != nil {
		t.Fatal(err)
	}

	for _, soll := range []string{`"pfad":"/api/v1/lan/prusa-connect/printers"`, `"gramm":36.2`, `"/api/oauth/token"`} {
		if !strings.Contains(log.String(), soll) {
			t.Errorf("Protokoll ohne %s", soll)
		}
	}
	if strings.Contains(log.String(), "spk_") {
		t.Error("Token im Protokoll")
	}
}

// Die Wege der Wellen 2 bis 4 mit dem echten Client: Füllstand, Kosten, neue
// Spule mit Gratis-Limit, Wartung mit Rückgängig.
func TestWellenMitEchtemClient(t *testing.T) {
	var log bytes.Buffer
	srv := httptest.NewServer(fakespooly.New(&log).Handler())
	defer srv.Close()

	ctx, abbruch := context.WithTimeout(context.Background(), 30*time.Second)
	defer abbruch()
	c := spooly.NewClient(srv.URL, t.TempDir(), "test")
	code, err := c.CodeHolen(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Warten(ctx, code); err != nil {
		t.Fatal(err)
	}

	key := strings.Repeat("cd", 16)
	if _, err := c.DruckerAnmelden(ctx, spooly.Drucker{Key: key, Name: "MK4S", Firmware: "8.0.2", Model: "MK4S", Serial: "SIM0002"}); err != nil {
		t.Fatal(err)
	}
	stand := spooly.Stand{HeadsState: []spooly.Kopf{{Type: "PLA", Exist: true}, {Type: "PETG", Exist: true}}}
	stand.Jobs = []spooly.Auftrag{{JobID: "j1", Filename: "box.bgcode", Status: "completed", Gemessen: []spooly.Gemessen{{Platz: 1, Gramm: 10, Quelle: "odometer"}}}}
	if _, err := c.StandMelden(ctx, key, stand); err != nil {
		t.Fatal(err)
	}

	d, err := c.Auftraege(ctx, key, []string{"j1"})
	if err != nil || len(d) != 1 || d[0].Cost == nil || *d[0].Cost != 0.43 || d[0].Currency != "EUR" || d[0].Spools[0].Cost == nil {
		t.Fatalf("Kosten: %+v, %v", d, err)
	}
	sp, err := c.Spulen(ctx)
	if err != nil || sp[2].FillLevel == nil || *sp[2].FillLevel != "crit" || sp[3].FillLevel == nil || *sp[3].FillLevel != "low" || sp[0].FillLevel != nil || !sp[0].LabelPrinted || sp[1].LabelPrinted {
		t.Fatalf("Füllstand und Etikett: %+v, %v", sp, err)
	}
	if st, err := c.Statistik(ctx, 2026, 12); err != nil || st.Grams != 2140 {
		t.Fatalf("statistik: %+v, %v", st, err)
	}

	w, err := c.Wartung(ctx)
	if err != nil || len(w.Tasks) != 4 || len(w.Printers) != 1 || w.Tasks[0].Status != "due" || w.Tasks[1].Status != "soon" {
		t.Fatalf("wartung: %+v, %v", w, err)
	}
	a, err := c.WartungErledigt(ctx, w.Tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if w, _ = c.Wartung(ctx); w.Tasks[0].Status != "ok" {
		t.Errorf("nach Erledigt: %+v", w.Tasks[0])
	}
	if err := c.AenderungZurueck(ctx, a.ChangeID); err != nil {
		t.Fatal(err)
	}
	if w, _ = c.Wartung(ctx); w.Tasks[0].Status != "due" {
		t.Errorf("nach Rückgängig: %+v", w.Tasks[0])
	}
	var api *spooly.APIFehler
	if err := c.AenderungZurueck(ctx, a.ChangeID); !errors.As(err, &api) || api.Code != "not_undoable" {
		t.Errorf("zweites Rückgängig: %v", err)
	}

	// Gratis-Konto, voll: das Anlegen scheitert mit den Zahlen des Limits.
	if r, err := http.Post(srv.URL+"/fake/konto", "application/json", strings.NewReader(`{"plan":"free","limit":5}`)); err != nil || r.StatusCode != 200 {
		t.Fatalf("konto setzen: %v", err)
	}
	_, err = c.SpuleAnlegen(ctx, spooly.NeueSpule{Material: "PLA", ColorHex: "#C0172F", SpoolSizeGrams: 1000, RemainingGrams: 250})
	if !errors.As(err, &api) || api.Code != "FILAMENT_LIMIT_REACHED" || api.Limit != 5 || api.Aktuell != 5 {
		t.Fatalf("Limit: %v", err)
	}
	if d, _ = c.Auftraege(ctx, key, []string{"j1"}); d[0].Cost != nil {
		t.Errorf("Gratis hat Kosten: %+v", d[0])
	}
	if r, err := http.Post(srv.URL+"/fake/konto", "application/json", strings.NewReader(`{"plan":"pro","limit":5}`)); err != nil || r.StatusCode != 200 {
		t.Fatalf("konto zurück: %v", err)
	}
	neu, err := c.SpuleAnlegen(ctx, spooly.NeueSpule{Material: "PLA", ColorHex: "#C0172F", SpoolSizeGrams: 1000, RemainingGrams: 250})
	if err != nil || neu.Spool == nil || neu.Spool.Number == nil || *neu.Spool.Number != 63 {
		t.Fatalf("anlegen: %+v, %v", neu, err)
	}
}
