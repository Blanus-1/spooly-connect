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
