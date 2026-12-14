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

func TestSlotsDruckeUndIch(t *testing.T) {
	c, gesehen := datenServer(t, map[string][]string{
		"/api/v1/slots":  {`{"items":[{"printer":"Core One","slot":"1-1","spool":{"id":"a","number":48,"title":"Galaxy","color_hex":"#2B2A33"},"slot_id":"sl1"},{"printer":"Core One","slot":"1-2","spool":null,"slot_id":null}]}`},
		"/api/v1/prints": {`{"items":[{"id":"p1","name":"a.bgcode","status":"success","finished_at":"2026-12-14T10:00:00Z","printer":"Core One","spools":[{"id":"a","number":48,"title":"Galaxy","grams":9.8}]}]}`},
		"/api/v1/me":     {`{"account":"pro","key_name":"Prusa Connect"}`},
	})
	ctx := context.Background()
	slots, err := c.Slots(ctx)
	if err != nil || len(slots) != 2 || slots[0].Spool == nil || *slots[0].Spool.Number != 48 || slots[1].SlotID != nil {
		t.Fatalf("Slots: %+v, %v", slots, err)
	}
	drucke, err := c.Drucke(ctx, 50)
	if err != nil || len(drucke) != 1 || drucke[0].Spools[0].Grams != 9.8 {
		t.Fatalf("Drucke: %+v, %v", drucke, err)
	}
	ich, err := c.Ich(ctx)
	if err != nil || ich.Account != "pro" {
		t.Fatalf("Ich: %+v, %v", ich, err)
	}
	if (*gesehen)[1].query != "limit=50" {
		t.Errorf("Drucke fragt mit %q", (*gesehen)[1].query)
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
