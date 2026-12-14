// Package abgleich bringt Connect und Spooly zusammen: Es liest Geräte und
// Ereignisse von Connect, rechnet den Verbrauch aus und meldet Stand und
// Drucke an Spooly.
package abgleich

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"path"
	"strings"
	"time"

	"github.com/Blanus-1/spooly-connect/internal/spooly"
	"github.com/Blanus-1/spooly-connect/internal/verbrauch"
	"github.com/Blanus-1/spooly-connect/internal/wire"
)

// Schluessel ist die feste Kennung eines Druckers in Spooly, abgeleitet aus
// der Geräte-ID in Connect.
func Schluessel(geraeteID string) string {
	summe := sha256.Sum256([]byte("spooly-connect:" + geraeteID))
	return hex.EncodeToString(summe[:])[:32]
}

// istPrusa filtert Geräte anderer Hersteller heraus, die Connect auch
// verwalten kann. Ohne Herstellerangabe nehmen wir sie mit.
func istPrusa(d wire.Device) bool {
	v := strings.ToLower(d.Vendor)
	return v == "" || strings.Contains(v, "prusa")
}

func drucker(d wire.Device) spooly.Drucker {
	name := d.Name
	if name == "" {
		name = d.Model
	}
	return spooly.Drucker{Key: Schluessel(d.ID), Name: name, Firmware: d.Firmware, Model: d.Model, Serial: d.Serial}
}

func zustandText(d wire.Device, pfad string) string {
	var s string
	if roh := d.State[pfad]; len(roh) > 0 {
		_ = json.Unmarshal(roh, &s)
	}
	return s
}

func zustandZahl(d wire.Device, pfad string) *float64 {
	var f *float64
	if roh := d.State[pfad]; len(roh) > 0 {
		_ = json.Unmarshal(roh, &f)
	}
	return f
}

// druckerStatus ist das Wort für printer_state: Connects /state in
// Kleinbuchstaben, offline für einen Drucker ohne Verbindung.
func druckerStatus(d wire.Device) string {
	if !d.Connected {
		return "offline"
	}
	if s := strings.ToLower(zustandText(d, "/state")); s != "" {
		return s
	}
	return "unknown"
}

// baueStand macht aus dem Zustand eines Geräts die Stand-Meldung ohne Drucke.
func baueStand(d wire.Device, plaetze []verbrauch.Platz) spooly.Stand {
	st := spooly.Stand{
		Firmware:     d.Firmware,
		ToolCount:    len(plaetze),
		PrinterState: druckerStatus(d),
		HeadsState:   baueKoepfe(plaetze),
		Live:         baueLive(d, plaetze),
	}
	if len(plaetze) == 0 {
		st.ToolCount = 1
	}
	return st
}

func baueKoepfe(plaetze []verbrauch.Platz) []spooly.Kopf {
	if len(plaetze) == 0 {
		return []spooly.Kopf{{Type: "NONE"}}
	}
	out := make([]spooly.Kopf, 0, len(plaetze))
	for _, p := range plaetze {
		if !p.Vorhanden {
			out = append(out, spooly.Kopf{Type: "NONE"})
			continue
		}
		art := p.Material
		if art == "" {
			art = "UNKNOWN"
		}
		out = append(out, spooly.Kopf{
			Type:      art,
			Color:     p.Farbe,
			Exist:     true,
			TagUID:    p.TagUID,
			FullG:     p.Voll,
			NominalG:  p.Nominal,
			ConsumedG: p.Verbraucht,
		})
	}
	return out
}

func baueLive(d wire.Device, plaetze []verbrauch.Platz) *spooly.Live {
	if !d.Connected {
		return nil
	}
	l := &spooly.Live{State: druckerStatus(d)}
	l.Filename = zustandText(d, "/job/display")
	if l.Filename == "" {
		if p := zustandText(d, "/job/path"); p != "" {
			l.Filename = path.Base(p)
		}
	}
	if f := zustandZahl(d, "/job/progress"); f != nil {
		l.Progress = *f
	}
	if f := zustandZahl(d, "/job/time_printing"); f != nil {
		l.PrintDuration = int64(*f)
	}
	if f := zustandZahl(d, "/job/time_remaining"); f != nil {
		l.RemainMinutes = int64(math.Round(*f / 60))
	}
	for _, p := range plaetze {
		if p.Aktiv {
			l.ActiveHead = p.Nr
			break
		}
	}
	return l
}

// druckStatus bildet das Ergebnis eines Drucks aus Connect auf Spooly ab.
func druckStatus(outcome string) string {
	switch outcome {
	case "finished":
		return "completed"
	case "cancelled":
		return "cancelled"
	case "failed":
		return "error"
	}
	return "unknown"
}

func dateiname(anzeige, pfad string) string {
	if anzeige != "" {
		return anzeige
	}
	if pfad == "" {
		return ""
	}
	return path.Base(pfad)
}

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// baueAuftrag macht aus job.settled einen Druck für Spooly. mess sind die
// gemessenen Gramm je Platz, plaetze der Zustand beim Ende (für Material und
// Farbe in den Metadaten).
func baueAuftrag(ev wire.JobSettled, plaetze []verbrauch.Platz, mess []verbrauch.Messung) spooly.Auftrag {
	a := spooly.Auftrag{
		JobID:         ev.JobID,
		Filename:      dateiname(ev.DisplayName, ev.Path),
		Status:        druckStatus(ev.Outcome),
		StartTime:     unix(ev.Started),
		EndTime:       unix(ev.Ended),
		PrintDuration: unix(ev.Ended) - unix(ev.Started),
	}
	if ev.TimePrintingKnown {
		a.PrintDuration = ev.TimePrintingS
	}
	if ev.FilamentUsedKnown {
		mm := ev.FilamentUsedMM
		a.FilamentUsedMM = &mm
	}
	a.Gemessen, a.Metadata = gemessen(plaetze, mess)
	return a
}

// auftragAusHistorie baut einen Druck aus einer Zeile von device.job_history.
// Dort steht kein Filament, Spooly rechnet dann ohne Messwerte.
func auftragAusHistorie(j wire.Job) (spooly.Auftrag, bool) {
	if j.Ended == nil {
		return spooly.Auftrag{}, false
	}
	return spooly.Auftrag{
		JobID:         j.ID,
		Filename:      dateiname(j.DisplayName, j.Path),
		Status:        druckStatus(j.Outcome),
		StartTime:     unix(j.Started),
		EndTime:       unix(*j.Ended),
		PrintDuration: unix(*j.Ended) - unix(j.Started),
	}, true
}

func gemessen(plaetze []verbrauch.Platz, mess []verbrauch.Messung) ([]spooly.Gemessen, *spooly.Metadaten) {
	if len(mess) == 0 {
		return nil, nil
	}
	out := make([]spooly.Gemessen, 0, len(mess))
	var arten, farben []string
	summe := 0.0
	for _, m := range mess {
		out = append(out, spooly.Gemessen{Platz: m.Platz, Gramm: m.Gramm, Quelle: m.Quelle})
		summe += m.Gramm
		for _, p := range plaetze {
			if p.Nr == m.Platz {
				arten = append(arten, p.Material)
				farben = append(farben, p.Farbe)
			}
		}
	}
	summe = math.Round(summe*100) / 100
	return out, &spooly.Metadaten{
		FilamentType:         strings.Join(arten, ";"),
		FilamentWeightTotalG: &summe,
		FilamentColors:       farben,
	}
}
