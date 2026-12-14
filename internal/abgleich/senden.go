package abgleich

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/blanus-1/spooly-connect/internal/puffer"
	"github.com/blanus-1/spooly-connect/internal/spooly"
	"github.com/blanus-1/spooly-connect/internal/verbrauch"
)

// anmelden meldet einen Drucker bei Spooly an (2a).
func (a *App) anmelden(ctx context.Context, id string) error {
	a.mu.Lock()
	g, m := a.z.Geraete[id], a.modelle[id]
	if g == nil {
		a.mu.Unlock()
		return errors.New("unbekanntes Gerät")
	}
	if m != nil {
		g.Anmeldung = drucker(m.Dev)
	}
	d := g.Anmeldung
	a.mu.Unlock()

	antwort, err := a.sp.DruckerAnmelden(ctx, d)
	if err != nil {
		return err
	}
	a.mu.Lock()
	g.Angemeldet = true
	g.Status = antwort.Status
	a.speichernLog()
	a.mu.Unlock()
	return nil
}

// meldeLive schickt den aktuellen Stand eines Druckers, wenn er sich geändert
// hat oder die Minute um ist.
func (a *App) meldeLive(ctx context.Context, id string) {
	a.mu.Lock()
	g, m := a.z.Geraete[id], a.modelle[id]
	jetzt := a.jetzt()
	if g == nil || m == nil || jetzt.Before(m.Pause) {
		a.mu.Unlock()
		return
	}
	body, err := json.Marshal(baueStand(m.Dev, verbrauch.Plaetze(m.Dev.State)))
	seit := jetzt.Sub(m.Zuletzt)
	faellig := seit >= herzschlag || (!bytes.Equal(body, m.Gesendet) && seit >= mindestAbstand)
	key, angemeldet := g.Key, g.Angemeldet
	a.mu.Unlock()
	if err != nil || !faellig {
		return
	}

	if !angemeldet {
		if err := a.anmelden(ctx, id); err != nil {
			a.behandle(id, err)
			return
		}
	}
	if _, err := a.sp.StandMelden(ctx, key, json.RawMessage(body)); err != nil {
		a.behandle(id, err)
		return
	}
	a.erfolg(id)

	a.mu.Lock()
	if m := a.modelle[id]; m != nil {
		m.Gesendet = body
		m.Zuletzt = jetzt
	}
	a.mu.Unlock()
}

// erfolg räumt Hinweise weg, nachdem Spooly etwas angenommen hat.
func (a *App) erfolg(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.neuVerb = false
	if g := a.z.Geraete[id]; g != nil {
		g.Kontakt = a.jetzt().Unix()
		a.schmutzig = true
	}
	if m := a.modelle[id]; m != nil {
		m.Hinweis, m.HinweisCode = "", ""
		m.Pause = time.Time{}
	}
}

// behandle merkt sich, was ein Fehler von Spooly für den Drucker heißt, und
// gibt die Klasse zurück.
func (a *App) behandle(id string, err error) spooly.Klasse {
	k := spooly.Klassifizieren(err)
	a.logf.Printf("spooly: %v", err)

	a.mu.Lock()
	defer a.mu.Unlock()
	g, m := a.z.Geraete[id], a.modelle[id]
	jetzt := a.jetzt()
	switch k {
	case spooly.KlasseNeuAnmelden:
		if g != nil {
			g.Angemeldet = false
		}
	case spooly.KlasseCloudAktiv:
		if m != nil {
			var api *spooly.APIFehler
			if errors.As(err, &api) {
				m.Hinweis = api.Message
			}
			m.HinweisCode = "cloud_active"
			m.Pause = jetzt.Add(10 * time.Minute)
		}
	case spooly.KlasseNeuVerbinden:
		a.neuVerb = true
	case spooly.KlasseWiederholen:
		if m != nil {
			m.Pause = jetzt.Add(30 * time.Second)
			if spooly.NichtFreigeschaltet(err) {
				m.HinweisCode = "not_enabled"
				m.Pause = jetzt.Add(5 * time.Minute)
			}
		}
	}
	return k
}

// ergebnis übersetzt den Fehler in eine Antwort für den Puffer. Bei 413 und
// 422 nimmt Spooly die Meldung nie an. Alles andere, auch 409 (der Drucker
// zieht von allein um, sobald die Cloud ihn offline führt), wird später mit
// wachsender Pause noch einmal versucht.
func (a *App) ergebnis(id string, err error) puffer.Ergebnis {
	if a.behandle(id, err) == spooly.KlasseVerwerfen {
		return puffer.Verwerfen
	}
	return puffer.Wiederholen
}

// sende ist der Weg aus dem Puffer zu Spooly.
func (a *App) sende(ctx context.Context, msg puffer.Meldung) puffer.Ergebnis {
	id := a.idZuKey(msg.Key)
	if id == "" {
		return puffer.Verwerfen
	}
	for versuch := 0; versuch < 2; versuch++ {
		a.mu.Lock()
		g := a.z.Geraete[id]
		angemeldet := g != nil && g.Angemeldet
		a.mu.Unlock()
		if g == nil {
			return puffer.Verwerfen
		}
		if !angemeldet {
			if err := a.anmelden(ctx, id); err != nil {
				return a.ergebnis(id, err)
			}
		}

		_, err := a.sp.StandMelden(ctx, msg.Key, msg.Body)
		if err == nil {
			a.erfolg(id)
			return puffer.Gesendet
		}
		if spooly.Klassifizieren(err) == spooly.KlasseNeuAnmelden && versuch == 0 {
			// Spooly kennt den Drucker nicht mehr: neu anmelden, dann noch einmal.
			a.logf.Print("spooly: Drucker unbekannt, melde neu an")
			a.mu.Lock()
			g.Angemeldet = false
			a.mu.Unlock()
			continue
		}
		return a.ergebnis(id, err)
	}
	return puffer.Wiederholen
}

func (a *App) idZuKey(key string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, g := range a.z.Geraete {
		if g.Key == key {
			return id
		}
	}
	return ""
}
