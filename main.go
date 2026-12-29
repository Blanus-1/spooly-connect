// Command spooly-connect ist die Erweiterung "Spooly" für Prusa Connect Local.
// Connect startet sie als eigenen Prozess und spricht über stdin und stdout mit
// ihr. Die Datei liegt im Wurzelordner, weil der Builder von Prusa dort
// "go build ." aufruft.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"sync/atomic"
	"syscall"

	"github.com/blanus-1/spooly-connect/internal/abgleich"
	"github.com/blanus-1/spooly-connect/internal/api"
	"github.com/blanus-1/spooly-connect/internal/materials"
	"github.com/blanus-1/spooly-connect/internal/puffer"
	"github.com/blanus-1/spooly-connect/internal/spooly"
	"github.com/blanus-1/spooly-connect/internal/wire"
)

// version muss mit module.yaml übereinstimmen, die CI prüft das. Connect nimmt
// nur MAJOR.MINOR.PATCH, ein Zusatz wie -beta.1 verhindert den Start.
const version = "0.1.0"

const (
	modulName  = "spooly-connect"
	vertrag    = "1.1.0"
	standardAn = "https://spooly.eu"
)

func main() {
	logf := log.New(os.Stderr, modulName+": ", 0)
	if err := run(logf); err != nil {
		logf.Print(err)
		os.Exit(1)
	}
}

func run(logf *log.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if _, err := os.Stdout.WriteString(wire.Mine().Line()); err != nil {
		return err
	}
	conn := wire.NewConn(os.Stdin, os.Stdout, logf)
	m := &modul{ctx: ctx, conn: conn, logf: logf}
	conn.Handle(wire.MethodInfo, m.info)
	conn.Handle(wire.MethodConfigure, m.konfigurieren)
	conn.Handle(wire.MethodShutdown, func(context.Context, json.RawMessage) (any, error) { return nil, nil })
	conn.Handle(wire.MethodServe, api.Serve(m.aktuell))
	return conn.Serve(ctx)
}

type modul struct {
	ctx  context.Context
	conn *wire.Conn
	logf *log.Logger
	app  atomic.Pointer[verbund]
}

// verbund gibt den Routen den Abgleich, den Client von Spooly und den Zugang
// zu Materials in die Hand.
type verbund struct {
	*abgleich.App
	*spooly.Client
	host *wire.Host
}

// Materials liest den Bestand von Materials. Ist es nicht installiert, kommt
// materials.ErrNichtDa zurück.
func (v *verbund) Materials(ctx context.Context, platz materials.Platz) (materials.Bestand, error) {
	return materials.Lesen(ctx, v.host, platz)
}

func (m *modul) info(context.Context, json.RawMessage) (any, error) {
	return wire.Info{
		Name:     modulName,
		Version:  version,
		Contract: vertrag,
		Serves:   []string{wire.MethodConfigure, wire.MethodServe},
		OpenAPI:  api.OpenAPI(),
	}, nil
}

func (m *modul) aktuell() api.Modul {
	if v := m.app.Load(); v != nil {
		return v
	}
	return nil
}

// einstellungen sind die Optionen aus module.yaml.
type einstellungen struct {
	SpoolyURL string `json:"spooly_url"`
}

// konfigurieren nimmt die Einstellungen und den Datenordner entgegen und
// startet den Abgleich.
func (m *modul) konfigurieren(_ context.Context, params json.RawMessage) (any, error) {
	if m.app.Load() != nil {
		return nil, errors.New("schon konfiguriert")
	}
	var s wire.Settings
	if err := json.Unmarshal(params, &s); err != nil {
		return nil, &wire.RPCError{Code: wire.CodeInvalidParams, Message: "Einstellungen nicht lesbar"}
	}

	e := einstellungen{SpoolyURL: standardAn}
	if len(s.Config) > 0 {
		dec := json.NewDecoder(bytes.NewReader(s.Config))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&e); err != nil {
			return nil, &wire.RPCError{Code: wire.CodeInvalidParams, Message: "unbekannte Einstellung: " + err.Error()}
		}
	}
	basis, err := pruefeURL(e.SpoolyURL)
	if err != nil {
		return nil, &wire.RPCError{Code: wire.CodeInvalidParams, Message: err.Error()}
	}
	if s.Grants == nil || s.Grants.Data == "" {
		return nil, &wire.RPCError{Code: wire.CodeInvalidParams, Message: "kein Datenordner zugeteilt"}
	}
	daten := filepath.Clean(s.Grants.Data)
	if err := os.MkdirAll(daten, 0o700); err != nil {
		return nil, err
	}

	puf := puffer.Oeffnen(filepath.Join(daten, "puffer.json"), puffer.StandardMax, m.logf)
	host := wire.NewHost(m.conn)
	client := spooly.NewClient(basis, daten, version)
	app := abgleich.New(abgleich.Config{
		Host:        host,
		Spooly:      client,
		Puffer:      puf,
		Datenordner: daten,
		SpoolyURL:   basis,
		Log:         m.logf,
	})
	m.app.Store(&verbund{App: app, Client: client, host: host})
	app.Start(m.ctx)
	m.logf.Printf("läuft, Spooly unter %s", basis)
	return nil, nil
}

// testURLEnv ist die Ausnahme für den Ende-zu-Ende-Test in der CI. Connect gibt
// einem Modul nur PATH, HOME, TZ, LANG, TMPDIR, die Proxy-Variablen und LC_*
// weiter, deshalb der Name.
const testURLEnv = "LC_SPOOLY_TEST_URL"

var testURLForm = regexp.MustCompile(`^http://127\.0\.0\.1:[0-9]{1,5}$`)

// pruefeURL lässt nur zu, was module.yaml unter egress angibt: spooly.eu und
// dev.spooly.eu über HTTPS. Nur wenn testURLEnv gesetzt ist und genau diese
// Adresse (http://127.0.0.1:<port>) kommt, gilt sie auch.
func pruefeURL(s string) (string, error) {
	if t := os.Getenv(testURLEnv); t != "" && s == t && testURLForm.MatchString(t) {
		return t, nil
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("spooly_url unlesbar: %w", err)
	}
	if u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") || (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
		return "", errors.New("spooly_url muss eine https-Adresse ohne Pfad sein")
	}
	switch u.Hostname() {
	case "spooly.eu", "dev.spooly.eu":
		return "https://" + u.Hostname(), nil
	}
	return "", errors.New("spooly_url darf nur spooly.eu oder dev.spooly.eu sein")
}
