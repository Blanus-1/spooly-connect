package abgleich

import (
	"slices"
	"strings"

	"github.com/blanus-1/spooly-connect/internal/spooly"
	"github.com/blanus-1/spooly-connect/internal/verbrauch"
)

// GeraetInfo ist ein Drucker, wie ihn die Oberfläche zeigt: die Plätze aus
// Connect, der Name, unter dem Spooly ihn kennt, und der laufende Druck.
type GeraetInfo struct {
	ID       string      `json:"device_id"`
	Key      string      `json:"key"`
	Name     string      `json:"name"`
	Model    string      `json:"model,omitempty"`
	Firmware string      `json:"firmware,omitempty"`
	Online   bool        `json:"online"`
	State    string      `json:"state"`
	Measured bool        `json:"measured"`
	Slots    []PlatzInfo `json:"slots"`
	Print    *DruckInfo  `json:"print,omitempty"`
}

// PlatzInfo ist ein Platz laut Drucker. NFC heißt, dass er die Spule über
// ihren Tag erkannt hat.
type PlatzInfo struct {
	Nr       int    `json:"nr"`
	Tool     string `json:"tool"`
	Present  bool   `json:"present"`
	Material string `json:"material,omitempty"`
	Color    string `json:"color,omitempty"`
	NFC      bool   `json:"nfc"`
	Active   bool   `json:"active"`
}

// DruckInfo ist der laufende Druck. Grams ist, was der aktive Platz bisher
// verbraucht hat, falls sich das messen lässt.
type DruckInfo struct {
	File          string   `json:"file"`
	Progress      float64  `json:"progress"`
	RemainMinutes int64    `json:"remain_minutes"`
	Active        int      `json:"active,omitempty"`
	Grams         *float64 `json:"grams,omitempty"`
}

// Geraete listet die bekannten Drucker nach Name.
func (a *App) Geraete() []GeraetInfo {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]GeraetInfo, 0, len(a.z.Geraete))
	for id, g := range a.z.Geraete {
		m := a.modelle[id]
		if m == nil {
			continue
		}
		plaetze := verbrauch.Plaetze(m.Dev.State)
		info := GeraetInfo{
			ID:       id,
			Key:      g.Key,
			Name:     g.Anmeldung.Name,
			Model:    m.Dev.Model,
			Firmware: m.Dev.Firmware,
			Online:   m.Dev.Connected,
			State:    druckerStatus(m.Dev),
			Slots:    make([]PlatzInfo, 0, len(plaetze)),
		}
		for _, p := range plaetze {
			if p.ZaehlerE != nil || p.ZaehlerG != nil {
				info.Measured = true
			}
			info.Slots = append(info.Slots, PlatzInfo{
				Nr:       p.Nr,
				Tool:     p.Werkzeug,
				Present:  p.Vorhanden,
				Material: p.Material,
				Color:    p.Farbe,
				NFC:      p.TagUID != "",
				Active:   p.Aktiv,
			})
		}
		if l := baueLive(m.Dev, plaetze); l != nil && l.State == "printing" {
			info.Print = &DruckInfo{File: l.Filename, Progress: l.Progress, RemainMinutes: l.RemainMinutes, Active: l.ActiveHead}
			if g.Lauf != nil {
				for _, ms := range g.Lauf.Ende(plaetze, nil) {
					if ms.Platz == l.ActiveHead {
						gramm := ms.Gramm
						info.Print.Grams = &gramm
					}
				}
			}
		}
		out = append(out, info)
	}
	slices.SortFunc(out, func(x, y GeraetInfo) int {
		if c := strings.Compare(x.Name, y.Name); c != 0 {
			return c
		}
		return strings.Compare(x.ID, y.ID)
	})
	return out
}

// JobInfo ist, was wir zu einem Druck aus Connect wissen. Läuft er noch, ist
// Ended 0, Grams das bisher Verbrauchte und Slot der aktive Platz.
type JobInfo struct {
	DeviceID string
	Printer  string
	File     string
	Ended    int64
	Measured bool
	Grams    float64
	Slot     int
}

// Job sucht einen Druck anhand der Job-ID aus Connect, den laufenden und die
// zuletzt gemeldeten.
func (a *App) Job(id string) (JobInfo, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for dev, g := range a.z.Geraete {
		m := a.modelle[dev]
		if g.Lauf != nil && g.Lauf.JobID == id && m != nil {
			plaetze := verbrauch.Plaetze(m.Dev.State)
			j := JobInfo{DeviceID: dev, Printer: g.Anmeldung.Name, Measured: true}
			if l := baueLive(m.Dev, plaetze); l != nil {
				j.File, j.Slot = l.Filename, l.ActiveHead
			}
			for _, ms := range g.Lauf.Ende(plaetze, nil) {
				j.Grams += ms.Gramm
			}
			return j, true
		}
		for _, n := range g.Notizen {
			if n.ID == id {
				return JobInfo{DeviceID: dev, Printer: g.Anmeldung.Name, File: n.Datei, Ended: n.Ende, Measured: n.Gemessen}, true
			}
		}
	}
	return JobInfo{}, false
}

// merkeNotiz hängt eine Notiz an und behält die letzten merkzahl.
func merkeNotiz(liste []Notiz, n Notiz) []Notiz {
	liste = append(liste, n)
	if len(liste) > merkzahl {
		liste = liste[len(liste)-merkzahl:]
	}
	return liste
}

// echtGemessen sagt, ob mindestens ein Platz aus Zähler oder Tag kommt.
func echtGemessen(gem []spooly.Gemessen) bool {
	for _, g := range gem {
		if g.Quelle != verbrauch.QuellePlan {
			return true
		}
	}
	return false
}
