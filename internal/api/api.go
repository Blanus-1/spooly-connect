// Package api bedient die HTTP-Routen des Moduls, die Connect über
// routes.serve an uns durchreicht.
package api

import (
	"context"
	_ "embed"
	"encoding/json"
	"net/http"

	"github.com/blanus-1/spooly-connect/internal/abgleich"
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
}

type anfrage struct {
	Method string `json:"method"`
	Path   string `json:"path"`
}

type antwort struct {
	Status  int                 `json:"status"`
	Headers map[string][]string `json:"headers"`
	Body    []byte              `json:"body"`
}

// Serve antwortet auf routes.serve. Vor plugin.configure liefert modul nil,
// dann gibt es 503.
func Serve(modul func() Modul) wire.Handler {
	return func(ctx context.Context, params json.RawMessage) (any, error) {
		var req anfrage
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, &wire.RPCError{Code: wire.CodeInvalidParams, Message: "Anfrage nicht lesbar"}
		}
		m := modul()
		if m == nil {
			return jsonAntwort(http.StatusServiceUnavailable, map[string]string{"error": "not_ready"}), nil
		}

		switch {
		case req.Path == "/status" && req.Method == http.MethodGet:
			return jsonAntwort(http.StatusOK, m.Status()), nil
		case req.Path == "/koppeln" && req.Method == http.MethodPost:
			return jsonAntwort(http.StatusOK, m.Koppeln(ctx)), nil
		case req.Path == "/trennen" && req.Method == http.MethodPost:
			return jsonAntwort(http.StatusOK, m.Trennen()), nil
		case req.Path == "/status" || req.Path == "/koppeln" || req.Path == "/trennen":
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
