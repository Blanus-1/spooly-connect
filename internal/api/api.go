// Package api bedient die HTTP-Routen des Moduls, die Connect über
// routes.serve an uns durchreicht. Die Oberfläche im Browser spricht nur mit
// diesen Routen und nie direkt mit spooly.eu.
package api

import (
	"context"
	_ "embed"
	"encoding/json"
	"net/http"
	"time"

	"github.com/blanus-1/spooly-connect/internal/abgleich"
	"github.com/blanus-1/spooly-connect/internal/materials"
	"github.com/blanus-1/spooly-connect/internal/spooly"
	"github.com/blanus-1/spooly-connect/internal/wire"
)

//go:embed openapi.json
var openAPI []byte

// OpenAPI ist die Beschreibung der Routen für plugin.info.
func OpenAPI() json.RawMessage {
	return openAPI
}

// Modul ist das, was die Routen vom Abgleich brauchen.
type Modul interface {
	Status() abgleich.Status
	Koppeln(ctx context.Context) abgleich.Status
	Trennen() abgleich.Status
	Geraete() []abgleich.GeraetInfo
	Job(id string) (abgleich.JobInfo, bool)
	Daten
}

// Daten sind die Aufrufe an Spooly und an Materials.
type Daten interface {
	Konto(ctx context.Context) (spooly.Konto, error)
	Spulen(ctx context.Context) ([]spooly.Spule, error)
	Plaetze(ctx context.Context, key string) (spooly.Plaetze, error)
	Auftraege(ctx context.Context, key string, ids []string) ([]spooly.JobDruck, error)
	Drucke(ctx context.Context, anzahl int) ([]spooly.Druck, error)
	SlotZuordnen(ctx context.Context, slotID, spuleID string, farbeOK bool) error
	SlotLeeren(ctx context.Context, slotID string) error
	Uebernehmen(ctx context.Context, a spooly.UebernahmeAnfrage) (spooly.UebernahmeAntwort, error)
	Materials(ctx context.Context, platz materials.Platz) (materials.Bestand, error)
	SpuleAnlegen(ctx context.Context, n spooly.NeueSpule) (spooly.Aenderung, error)
	Statistik(ctx context.Context, jahr, monat int) (spooly.Statistik, error)
	Wartung(ctx context.Context) (spooly.Wartung, error)
	WartungErledigt(ctx context.Context, aufgabe string) (spooly.Aenderung, error)
	AenderungZurueck(ctx context.Context, id int) error
}

type anfrage struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Query  string `json:"query"`
	Body   []byte `json:"body"`
}

type antwort struct {
	Status  int                 `json:"status"`
	Headers map[string][]string `json:"headers"`
	Body    []byte              `json:"body"`
}

type handler func(ctx context.Context, m Modul, req anfrage) antwort

type route struct{ methode, pfad string }

// Daten von Spooly bleiben so lange im Speicher, damit die Oberfläche die
// Schnittstelle (Tageslimit des Schlüssels) nicht bei jedem Öffnen belastet.
const ablauf = 20 * time.Second

// Serve antwortet auf routes.serve. Vor plugin.configure liefert modul nil,
// dann gibt es 503.
func Serve(modul func() Modul) wire.Handler {
	d := &dienst{speicher: map[string]eintrag{}, jetzt: time.Now}
	routen := map[route]handler{}
	pfade := map[string]bool{}
	setze := func(methode, pfad string, h handler) {
		routen[route{methode, pfad}] = h
		pfade[pfad] = true
	}
	setze(http.MethodGet, "/status", d.status)
	setze(http.MethodPost, "/koppeln", d.koppeln)
	setze(http.MethodPost, "/trennen", d.trennen)
	setze(http.MethodGet, "/konto", d.konto)
	setze(http.MethodGet, "/spulen", d.spulen)
	setze(http.MethodGet, "/plaetze", d.plaetze)
	setze(http.MethodPost, "/plaetze/setzen", d.setzen)
	setze(http.MethodPost, "/plaetze/leeren", d.leeren)
	setze(http.MethodGet, "/jobs", d.jobs)
	setze(http.MethodGet, "/materials", d.materials)
	setze(http.MethodPost, "/uebernahme", d.uebernahme)
	setze(http.MethodPost, "/spulen/neu", d.spuleNeu)
	setze(http.MethodGet, "/karte", d.karte)
	setze(http.MethodGet, "/wartung", d.wartung)
	setze(http.MethodPost, "/wartung/erledigt", d.erledigt)
	setze(http.MethodPost, "/wartung/rueckgaengig", d.rueckgaengig)

	return func(ctx context.Context, params json.RawMessage) (any, error) {
		var req anfrage
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, &wire.RPCError{Code: wire.CodeInvalidParams, Message: "Anfrage nicht lesbar"}
		}
		m := modul()
		if m == nil {
			return jsonAntwort(http.StatusServiceUnavailable, map[string]string{"error": "not_ready"}), nil
		}
		if h, ok := routen[route{req.Method, req.Path}]; ok {
			return h(ctx, m, req), nil
		}
		if pfade[req.Path] {
			return jsonAntwort(http.StatusMethodNotAllowed, map[string]string{"error": "method_not_allowed"}), nil
		}
		return jsonAntwort(http.StatusNotFound, map[string]string{"error": "not_found"}), nil
	}
}

func jsonAntwort(status int, v any) antwort {
	roh, err := json.Marshal(v)
	if err != nil {
		status, roh = http.StatusInternalServerError, []byte(`{"error":"internal"}`)
	}
	return antwort{
		Status:  status,
		Headers: map[string][]string{"Content-Type": {"application/json"}, "Cache-Control": {"no-store"}},
		Body:    roh,
	}
}
