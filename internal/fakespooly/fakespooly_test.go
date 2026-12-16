package fakespooly_test

import (
	"bytes"
	"context"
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
	if sp, err := c.Spulen(ctx); err != nil || len(sp) != 2 {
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
