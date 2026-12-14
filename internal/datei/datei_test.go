package datei

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSchreibenLesen(t *testing.T) {
	pfad := filepath.Join(t.TempDir(), "unter", "a.json")
	var leer map[string]int
	if err := Lesen(pfad, &leer); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fehlende Datei: %v", err)
	}

	if err := Schreiben(pfad, map[string]int{"x": 1}); err != nil {
		t.Fatal(err)
	}
	var got map[string]int
	if err := Lesen(pfad, &got); err != nil || got["x"] != 1 {
		t.Fatalf("got %v, %v", got, err)
	}

	info, err := os.Stat(pfad)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("Rechte %v", info.Mode().Perm())
	}

	// Kein Rest von Zwischendateien.
	eintraege, _ := os.ReadDir(filepath.Dir(pfad))
	if len(eintraege) != 1 {
		t.Errorf("%d Dateien statt 1", len(eintraege))
	}
}
