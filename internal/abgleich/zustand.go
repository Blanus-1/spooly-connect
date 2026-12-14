package abgleich

import (
	"time"

	"github.com/blanus-1/spooly-connect/internal/spooly"
	"github.com/blanus-1/spooly-connect/internal/verbrauch"
	"github.com/blanus-1/spooly-connect/internal/wire"
)

// Geraet ist, was wir über einen Drucker über Neustarts hinweg wissen.
type Geraet struct {
	Key         string          `json:"key"`
	Anmeldung   spooly.Drucker  `json:"anmeldung"`
	Angemeldet  bool            `json:"angemeldet"`
	Status      string          `json:"status,omitempty"`
	Lauf        *verbrauch.Lauf `json:"lauf,omitempty"`
	HistorieBis int64           `json:"historie_bis,omitempty"`
	HistorieOK  bool            `json:"historie_ok,omitempty"`
	Bekannt     []string        `json:"bekannt,omitempty"`
	Notizen     []Notiz         `json:"notizen,omitempty"`
	Kontakt     int64           `json:"kontakt,omitempty"`
}

// Notiz merkt sich, was wir zu einem gemeldeten Druck wissen, damit die
// Oberfläche ihn in Spooly wiederfindet. Gemessen heißt: Zähler oder Tag
// lieferten die Gramm, nicht nur der Plan.
type Notiz struct {
	ID       string `json:"id"`
	Datei    string `json:"datei"`
	Ende     int64  `json:"ende"`
	Gemessen bool   `json:"gemessen,omitempty"`
}

// Zustand ist die Datei im Datenordner.
type Zustand struct {
	Cursor  string             `json:"cursor,omitempty"`
	Geraete map[string]*Geraet `json:"geraete"`
}

// Modell ist der flüchtige Stand eines Geräts im Speicher.
type Modell struct {
	Dev         wire.Device
	Gesendet    []byte
	Zuletzt     time.Time
	Pause       time.Time
	Hinweis     string
	HinweisCode string
}
