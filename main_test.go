package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/blanus-1/spooly-connect/internal/wire"
)

func TestPruefeURL(t *testing.T) {
	gut := map[string]string{
		"https://spooly.eu":      "https://spooly.eu",
		"https://spooly.eu/":     "https://spooly.eu",
		"https://dev.spooly.eu":  "https://dev.spooly.eu",
		"https://spooly.eu:443/": "https://spooly.eu",
	}
	for in, want := range gut {
		if got, err := pruefeURL(in); err != nil || got != want {
			t.Errorf("pruefeURL(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{
		"http://spooly.eu",
		"https://spooly.eu.example.com",
		"https://example.com",
		"https://user@spooly.eu",
		"https://spooly.eu:8443",
		"https://spooly.eu/api",
		"https://spooly.eu?x=1",
		"spooly.eu",
		"",
	} {
		if got, err := pruefeURL(in); err == nil {
			t.Errorf("pruefeURL(%q) = %q, sollte scheitern", in, got)
		}
	}
}

func TestPruefeURLTestAusnahme(t *testing.T) {
	const lokal = "http://127.0.0.1:18080"
	// ohne Variable bleibt http auf localhost verboten
	if got, err := pruefeURL(lokal); err == nil {
		t.Errorf("ohne Variable: %q, sollte scheitern", got)
	}

	t.Setenv(testURLEnv, lokal)
	if got, err := pruefeURL(lokal); err != nil || got != lokal {
		t.Errorf("pruefeURL(%q) = %q, %v", lokal, got, err)
	}
	// nur genau die gesetzte Adresse, sonst bleibt alles wie sonst
	for _, in := range []string{"http://127.0.0.1:18081", "http://localhost:18080", "http://127.0.0.1:18080/x", "http://10.0.0.1:18080"} {
		if got, err := pruefeURL(in); err == nil {
			t.Errorf("pruefeURL(%q) = %q, sollte scheitern", in, got)
		}
	}
	if got, err := pruefeURL("https://dev.spooly.eu"); err != nil || got != "https://dev.spooly.eu" {
		t.Errorf("dev.spooly.eu: %q, %v", got, err)
	}

	// eine Variable in falscher Form öffnet nichts
	t.Setenv(testURLEnv, "http://10.0.0.1:80")
	if got, err := pruefeURL("http://10.0.0.1:80"); err == nil {
		t.Errorf("fremde Adresse: %q, sollte scheitern", got)
	}
}

func TestInfoPasstZumManifest(t *testing.T) {
	m := &modul{}
	roh, err := m.info(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	info := roh.(wire.Info)

	manifest, err := os.ReadFile("module.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), "\nname: "+info.Name+"\n") || !strings.Contains(string(manifest), "\nversion: "+info.Version+"\n") {
		t.Errorf("Name %s oder Version %s stehen nicht in module.yaml", info.Name, info.Version)
	}
	if len(info.Serves) != 2 || !json.Valid(info.OpenAPI) {
		t.Errorf("Info: %+v", info)
	}
}

func TestKonfigurierenLehntAb(t *testing.T) {
	m := &modul{}
	cases := map[string]string{
		"unbekannte Option": `{"config":{"zufall":1},"grants":{"data":"` + t.TempDir() + `"}}`,
		"falsche Adresse":   `{"config":{"spooly_url":"https://example.com"},"grants":{"data":"` + t.TempDir() + `"}}`,
		"kein Datenordner":  `{"config":{}}`,
		"Müll":              `[1]`,
	}
	for name, params := range cases {
		if _, err := m.konfigurieren(context.Background(), json.RawMessage(params)); err == nil {
			t.Errorf("%s: kein Fehler", name)
		}
	}
	if m.app.Load() != nil {
		t.Error("trotz Fehlern gestartet")
	}
}
