package api

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/blanus-1/spooly-connect/internal/abgleich"
	"github.com/blanus-1/spooly-connect/internal/wire"
)

type fake struct {
	aufrufe []string
}

func (f *fake) Status() abgleich.Status {
	f.aufrufe = append(f.aufrufe, "status")
	return abgleich.Status{State: "paired", Printers: []abgleich.DruckerStatus{}}
}

func (f *fake) Koppeln(context.Context) abgleich.Status {
	f.aufrufe = append(f.aufrufe, "koppeln")
	return abgleich.Status{State: "waiting", Code: "ABCD-EFGH", Printers: []abgleich.DruckerStatus{}}
}

func (f *fake) Trennen() abgleich.Status {
	f.aufrufe = append(f.aufrufe, "trennen")
	return abgleich.Status{State: "unpaired", Printers: []abgleich.DruckerStatus{}}
}

func rufe(t *testing.T, h wire.Handler, methode, pfad string) antwort {
	t.Helper()
	params, _ := json.Marshal(map[string]any{"method": methode, "path": pfad, "principal": "user:1"})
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
	erwartet := map[string]string{"/status": "get", "/koppeln": "post", "/trennen": "post"}
	for pfad, methode := range erwartet {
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
	}
	if len(doc.Paths) != len(erwartet) {
		t.Errorf("%d Pfade beschrieben, %d bedient", len(doc.Paths), len(erwartet))
	}
}
