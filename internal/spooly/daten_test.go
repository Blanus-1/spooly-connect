package spooly

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type mitschnitt struct {
	methode, pfad, query, body string
}

// datenServer schickt je Pfad die nächste Antwort aus der Liste und schneidet
// die Anfragen mit.
func datenServer(t *testing.T, antworten map[string][]string) (*Client, *[]mitschnitt) {
	t.Helper()
	var mu sync.Mutex
	var gesehen []mitschnitt
	zaehler := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		roh, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		gesehen = append(gesehen, mitschnitt{r.Method, r.URL.Path, r.URL.RawQuery, string(roh)})
		liste := antworten[r.URL.Path]
		if len(liste) == 0 {
			http.NotFound(w, r)
			return
		}
		i := min(zaehler[r.URL.Path], len(liste)-1)
		zaehler[r.URL.Path]++
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, liste[i])
	}))
	t.Cleanup(srv.Close)
	c := NewClient(srv.URL, t.TempDir(), "9.9.9")
	c.tokens = Tokens{Access: "x"}
	return c, &gesehen
}

func TestSpulenLiestAlleSeiten(t *testing.T) {
	var erste []string
	for i := range 100 {
		erste = append(erste, fmt.Sprintf(`{"id":"s%d","number":%d,"title":"T%d"}`, i, i, i))
	}
	c, gesehen := datenServer(t, map[string][]string{"/api/v1/spools": {
		`{"items":[` + strings.Join(erste, ",") + `],"total":101,"limit":100,"offset":0}`,
		`{"items":[{"id":"s100","number":100,"title":"T100"}],"total":101,"limit":100,"offset":100}`,
	}})
	spulen, err := c.Spulen(context.Background())
	if err != nil || len(spulen) != 101 || spulen[100].ID != "s100" {
		t.Fatalf("Spulen: %d, %v", len(spulen), err)
	}
	if len(*gesehen) != 2 || (*gesehen)[1].query != "limit=100&offset=100" {
		t.Errorf("Anfragen: %+v", *gesehen)
	}
}

func TestPlaetzeAuftraegeDruckeUndKonto(t *testing.T) {
	c, gesehen := datenServer(t, map[string][]string{
		"/api/v1/lan/prusa-connect/printers/k1/slots": {`{"printer_id":"lan_1","autopilot":true,"slots":[{"platz":1,"slot_id":"sl1","zustand":"zugeordnet","spool":{"id":"a","number":48,"title":"Galaxy","material":"PLA","color_hex":"#2B2A33","remaining_grams":612.5},"quelle":"nfc"},{"platz":2,"slot_id":"sl2","zustand":"leer","spool":null,"quelle":null}]}`},

		"/api/v1/lan/prusa-connect/printers/k1/prints": {`{"prints":[{"job_id":"j1","print_id":"p1","status":"success","grams":14.4,"gemessen":true,"offen":false,"spools":[{"id":"a","number":48,"title":"Galaxy","grams":9.8}]}]}`},

		"/api/v1/lan/prusa-connect/konto": {`{"email_hint":"to•••••@gmail.com","plan":"pro"}`},

		"/api/v1/prints": {`{"items":[{"id":"p1","name":"a.bgcode","status":"success","finished_at":"2026-12-14T10:00:00Z","printer":"Core One","spools":[{"id":"a","number":48,"title":"Galaxy","grams":9.8}]}]}`},
	})
	ctx := context.Background()
	pl, err := c.Plaetze(ctx, "k1")
	if err != nil || !pl.Autopilot || len(pl.Slots) != 2 || pl.Slots[0].Spool == nil || *pl.Slots[0].Spool.Number != 48 || pl.Slots[1].Spool != nil || pl.Slots[1].SlotID != "sl2" {
		t.Fatalf("Plaetze: %+v, %v", pl, err)
	}
	jobs, err := c.Auftraege(ctx, "k1", []string{"j1", "j2"})
	if err != nil || len(jobs) != 1 || !jobs[0].Gemessen || jobs[0].Spools[0].Grams != 9.8 {
		t.Fatalf("Auftraege: %+v, %v", jobs, err)
	}
	if q := (*gesehen)[1].query; q != "ids=j1%2Cj2" {
		t.Errorf("Auftraege fragt mit %q", q)
	}
	drucke, err := c.Drucke(ctx, 50)
	if err != nil || len(drucke) != 1 || drucke[0].Spools[0].Grams != 9.8 {
		t.Fatalf("Drucke: %+v, %v", drucke, err)
	}
	konto, err := c.Konto(ctx)
	if err != nil || konto.Plan != "pro" || konto.EmailHint != "to•••••@gmail.com" {
		t.Fatalf("Konto: %+v, %v", konto, err)
	}
	if (*gesehen)[2].query != "limit=50" {
		t.Errorf("Drucke fragt mit %q", (*gesehen)[2].query)
	}
}

func TestSlotAendern(t *testing.T) {
	c, gesehen := datenServer(t, map[string][]string{
		"/api/v1/slots/a b": {`{"change_id":1,"summary":"ok"}`},
	})
	ctx := context.Background()
	if err := c.SlotZuordnen(ctx, "a b", "sp1", true); err != nil {
		t.Fatal(err)
	}
	if err := c.SlotLeeren(ctx, "a b"); err != nil {
		t.Fatal(err)
	}
	g := *gesehen
	if len(g) != 2 || g[0].methode != "PUT" || g[1].methode != "DELETE" {
		t.Fatalf("Anfragen: %+v", g)
	}
	var b map[string]any
	if json.Unmarshal([]byte(g[0].body), &b) != nil || b["spool_id"] != "sp1" || b["confirm_color"] != true {
		t.Errorf("Körper: %s", g[0].body)
	}
}

func TestSlotFehlerBleibtLesbar(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"detail":{"code":"andere_farbe","message":"Der Drucker meldet Rot."}}`)
	}))
	defer srv.Close()
	c := NewClient(srv.URL, t.TempDir(), "9.9.9")
	c.tokens = Tokens{Access: "x"}
	err := c.SlotZuordnen(context.Background(), "s", "sp", false)
	var api *APIFehler
	if !asAPI(err, &api) || api.Code != "andere_farbe" || api.Status != 409 {
		t.Errorf("Fehler: %v", err)
	}
}

func asAPI(err error, ziel **APIFehler) bool {
	a, ok := err.(*APIFehler)
	*ziel = a
	return ok
}

func TestUebernehmen(t *testing.T) {
	c, gesehen := datenServer(t, map[string][]string{
		"/api/v1/import/prusa-materials": {`{"gefunden":3,"neu":2,"schon_da":1,"passen":1,"limit":20,"pro":false,"angelegt":0,"zugeordnet":0,"spulen":[{"materials_id":"m1","status":"neu","spool_id":null},{"materials_id":"m2","status":"ueber_limit"}]}`},
	})
	r, err := c.Uebernehmen(context.Background(), UebernahmeAnfrage{DryRun: true, NurWasPasst: true, Spools: []map[string]string{{"materials_id": "m1"}}})
	if err != nil || r.Gefunden != 3 || r.Passen != 1 || r.Limit == nil || *r.Limit != 20 || len(r.Spulen) != 2 || r.Spulen[1].Status != "ueber_limit" {
		t.Fatalf("Antwort: %+v, %v", r, err)
	}
	var b map[string]any
	if json.Unmarshal([]byte((*gesehen)[0].body), &b) != nil || b["dry_run"] != true || b["nur_was_passt"] != true || len(b["spools"].([]any)) != 1 {
		t.Errorf("Körper: %s", (*gesehen)[0].body)
	}
}

func TestSpuleAnlegenUndLimit(t *testing.T) {
	c, gesehen := datenServer(t, map[string][]string{"/api/v1/spools": {`{"change_id":7,"summary":"Spule angelegt","spool":{"id":"sp9","number":9,"title":"PLA Rot"}}`}})
	a, err := c.SpuleAnlegen(context.Background(), NeueSpule{ColorHex: "#C0172F", Material: "PLA", SpoolSizeGrams: 1000, RemainingGrams: 250})
	if err != nil || a.ChangeID != 7 || a.Spool == nil || a.Spool.ID != "sp9" {
		t.Fatalf("anlegen: %+v, %v", a, err)
	}
	g := (*gesehen)[0]
	if g.methode != "POST" || !strings.Contains(g.body, `"material":"PLA"`) || !strings.Contains(g.body, `"remaining_grams":250`) {
		t.Errorf("Anfrage: %+v", g)
	}

	for _, body := range []string{
		`{"detail":{"code":"FILAMENT_LIMIT_REACHED","message":"voll","current":20,"limit":20}}`,
		`{"detail":{"code":"FILAMENT_LIMIT_REACHED","message":"voll","data":{"current":20,"limit":20}}}`,
	} {
		f := apiFehler(403, []byte(body))
		if f.Code != "FILAMENT_LIMIT_REACHED" || f.Limit != 20 || f.Aktuell != 20 {
			t.Errorf("Fehler: %+v", f)
		}
	}
	if f := apiFehler(403, []byte(`{"detail":"nein"}`)); f.Limit != 0 {
		t.Errorf("ohne Zahlen: %+v", f)
	}
}

func TestWartungUndRueckgaengig(t *testing.T) {
	c, gesehen := datenServer(t, map[string][]string{
		"/api/v1/maintenance": {`{"printers":[{"printer_id":"lan_1","hours":214.5,"hours_confirmed":false}],"tasks":[{"id":"t1","printer_id":"lan_1","name":"Riemen spannen","status":"due","metric":"hours","interval":500,"remaining":-6,"snoozed_until":null}]}`},

		"/api/v1/maintenance/tasks/t1/complete": {`{"change_id":11,"summary":"erledigt"}`},

		"/api/v1/lan/prusa-connect/changes/11/undo": {`{"ok":true}`},

		"/api/v1/statistics": {`{"currency":"EUR","grams":2140,"filament_cost":61.8}`},
	})
	ctx := context.Background()
	w, err := c.Wartung(ctx)
	if err != nil || len(w.Tasks) != 1 || w.Tasks[0].Remaining != -6 || w.Printers[0].Hours != 214.5 {
		t.Fatalf("wartung: %+v, %v", w, err)
	}
	a, err := c.WartungErledigt(ctx, "t1")
	if err != nil || a.ChangeID != 11 {
		t.Fatalf("erledigt: %+v, %v", a, err)
	}
	if err := c.AenderungZurueck(ctx, a.ChangeID); err != nil {
		t.Fatal(err)
	}
	s, err := c.Statistik(ctx, 2026, 12)
	if err != nil || s.Grams != 2140 || s.Currency != "EUR" {
		t.Fatalf("statistik: %+v, %v", s, err)
	}
	if g := (*gesehen)[3]; g.query != "year=2026&month=12" {
		t.Errorf("Statistik-Anfrage: %+v", g)
	}
}
