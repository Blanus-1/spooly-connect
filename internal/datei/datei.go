// Package datei liest und schreibt kleine JSON-Dateien im Datenordner.
package datei

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Lesen liest die JSON-Datei in v. Fehlt sie, kommt os.ErrNotExist zurück
// und v bleibt unverändert.
func Lesen(pfad string, v any) error {
	roh, err := os.ReadFile(pfad)
	if err != nil {
		return err
	}
	return json.Unmarshal(roh, v)
}

// Schreiben schreibt v als JSON. Erst in eine Nachbardatei, dann umbenennen,
// damit nach einem Absturz nie eine halbe Datei liegt.
func Schreiben(pfad string, v any) error {
	roh, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(pfad), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(pfad), filepath.Base(pfad)+".*.tmp")
	if err != nil {
		return err
	}
	// CreateTemp legt die Datei schon mit 0600 an.
	_, err = tmp.Write(roh)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), pfad); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}
