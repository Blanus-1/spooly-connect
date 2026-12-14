package abgleich

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Blanus-1/spooly-connect/internal/spooly"
)

// DruckerStatus ist ein Drucker in der Statusantwort.
type DruckerStatus struct {
	Name         string `json:"name"`
	Online       bool   `json:"online"`
	State        string `json:"state"`
	SpoolyStatus string `json:"spooly_status,omitempty"`
	Notice       string `json:"notice,omitempty"`
	NoticeCode   string `json:"notice_code,omitempty"`
	LastContact  int64  `json:"last_contact,omitempty"`
}

// Status ist, was die Einstellungsseite zeigt. state ist unpaired, waiting, paired
// oder reconnect.
type Status struct {
	State       string          `json:"state"`
	Code        string          `json:"code,omitempty"`
	CodeURL     string          `json:"code_url,omitempty"`
	CodeUntil   int64           `json:"code_until,omitempty"`
	CodeError   string          `json:"code_error,omitempty"`
	SpoolyURL   string          `json:"spooly_url"`
	Printers    []DruckerStatus `json:"printers"`
	Buffer      int             `json:"buffer"`
	LastContact int64           `json:"last_contact,omitempty"`
}

// kopplung ist ein Kopplungsversuch, der gerade läuft oder gescheitert ist.
type kopplung struct {
	code    spooly.Geraetecode
	bis     time.Time
	laeuft  bool
	fehler  string
	abbruch context.CancelFunc
}

// Koppeln startet die Kopplung: Es holt einen Code, den der Nutzer in Spooly
// bestätigt, und wartet im Hintergrund auf die Bestätigung. Läuft schon eine
// Kopplung oder ist das Modul gekoppelt, ändert sich nichts.
func (a *App) Koppeln(ctx context.Context) Status {
	a.mu.Lock()
	jetzt := a.jetzt()
	if a.kopplung != nil && a.kopplung.laeuft && jetzt.Before(a.kopplung.bis) {
		a.mu.Unlock()
		return a.status(true)
	}
	if a.sp.Gekoppelt() && !a.neuVerb {
		a.mu.Unlock()
		return a.status(false)
	}
	// Platzhalter, damit zwei gleichzeitige Aufrufe nicht zwei Codes holen.
	// Er trägt schon den Kontext, damit Trennen auch das Holen des Codes
	// abbrechen kann. Jeder Versuch hat seinen eigenen.
	kctx, abbruch := context.WithCancel(a.ctx)
	platz := &kopplung{laeuft: true, bis: jetzt.Add(30 * time.Second), abbruch: abbruch}
	a.kopplung = platz
	a.mu.Unlock()

	// Bricht die Anfrage ab, bricht auch der Versuch ab. Danach nicht mehr:
	// Das Warten läuft weiter, wenn die Antwort an den Browser raus ist.
	stopp := context.AfterFunc(ctx, abbruch)
	code, err := a.sp.CodeHolen(kctx)
	stopp()

	a.mu.Lock()
	if a.kopplung != platz {
		// Inzwischen getrennt: nichts mehr eintragen.
		a.mu.Unlock()
		abbruch()
		return a.status(false)
	}
	if err != nil {
		a.logf.Printf("kopplung: %v", err)
		a.kopplung = &kopplung{fehler: "unreachable"}
		a.mu.Unlock()
		abbruch()
		return a.status(false)
	}
	gueltig := time.Duration(code.ExpiresIn) * time.Second
	if gueltig <= 0 {
		gueltig = 10 * time.Minute
	}
	k := &kopplung{code: code, bis: jetzt.Add(gueltig), laeuft: true, abbruch: abbruch}
	a.kopplung = k
	a.mu.Unlock()

	go a.warteAufKopplung(kctx, k)
	return a.status(true)
}

func (a *App) warteAufKopplung(ctx context.Context, k *kopplung) {
	defer k.abbruch()
	err := a.sp.Warten(ctx, k.code)

	a.mu.Lock()
	k.laeuft = false
	switch {
	case a.kopplung != k:
		// Inzwischen getrennt oder neu gestartet, das Ergebnis gilt nicht mehr.
	case err == nil:
		a.kopplung = nil
		a.neuVerb = false
	case ctx.Err() != nil:
		a.kopplung = nil
	case errors.Is(err, spooly.ErrAbgelehnt):
		k.fehler = "denied"
	case errors.Is(err, spooly.ErrAbgelaufen):
		k.fehler = "expired"
	default:
		a.logf.Printf("kopplung: %v", err)
		k.fehler = "failed"
	}
	a.mu.Unlock()

	if err == nil && ctx.Err() == nil {
		a.logf.Print("kopplung: verbunden")
		a.puffer.Wecken()
		a.weckeAbo()
	}
}

// Trennen vergisst die Kopplung samt Token, Puffer und Merkzettel. Die Drucker
// in Spooly bleiben, wie sie sind.
func (a *App) Trennen() Status {
	// Erst eine laufende Kopplung abbrechen, sonst schreibt sie die Token
	// gleich wieder hin.
	a.mu.Lock()
	if a.kopplung != nil && a.kopplung.abbruch != nil {
		a.kopplung.abbruch()
	}
	a.kopplung = nil
	a.mu.Unlock()

	if err := a.sp.Abmelden(); err != nil {
		a.logf.Printf("trennen: %v", err)
	}
	if err := a.puffer.Leeren(); err != nil {
		a.logf.Printf("trennen: %v", err)
	}

	a.mu.Lock()
	a.neuVerb = false
	a.z.Cursor = ""
	for _, g := range a.z.Geraete {
		*g = Geraet{Key: g.Key, Anmeldung: g.Anmeldung}
	}
	for _, m := range a.modelle {
		m.Gesendet, m.Hinweis, m.HinweisCode = nil, "", ""
		m.Zuletzt, m.Pause = time.Time{}, time.Time{}
	}
	a.speichernLog()
	a.mu.Unlock()
	return a.Status()
}

// Status sagt, wie es um die Kopplung und die Drucker steht. Den Code zeigt es
// nicht: Wer ihn in Spooly bestätigt, bekommt die Daten dieses Servers. Den Code
// gibt nur Koppeln heraus, und das darf in Connect nur, wer den Server bedienen
// darf.
func (a *App) Status() Status {
	return a.status(false)
}

func (a *App) status(mitCode bool) Status {
	gekoppelt := a.sp.Gekoppelt()
	wartend := a.puffer.Laenge()

	a.mu.Lock()
	defer a.mu.Unlock()
	st := Status{State: "unpaired", SpoolyURL: a.url, Buffer: wartend, Printers: []DruckerStatus{}}
	switch {
	case a.kopplung != nil && a.kopplung.laeuft:
		st.State = "waiting"
		if mitCode {
			st.Code = a.kopplung.code.UserCode
			st.CodeURL = a.kopplung.code.VerificationURIComplete
			st.CodeUntil = a.kopplung.bis.Unix()
		}
	case a.neuVerb:
		st.State = "reconnect"
	case gekoppelt:
		st.State = "paired"
	}
	if a.kopplung != nil && !a.kopplung.laeuft {
		st.CodeError = a.kopplung.fehler
	}

	for id, g := range a.z.Geraete {
		d := DruckerStatus{Name: g.Anmeldung.Name, SpoolyStatus: spoolyStatus(g.Status), LastContact: g.Kontakt}
		if g.Kontakt > st.LastContact {
			st.LastContact = g.Kontakt
		}
		if m := a.modelle[id]; m != nil {
			d.Online = m.Dev.Connected
			d.Notice, d.NoticeCode = m.Hinweis, m.HinweisCode
		}
		switch {
		case d.NoticeCode == "cloud_active":
			d.State = "cloud_active"
		case g.Angemeldet:
			d.State = "ok"
		default:
			d.State = "pending"
		}
		st.Printers = append(st.Printers, d)
	}
	slices.SortFunc(st.Printers, func(x, y DruckerStatus) int {
		return strings.Compare(x.Name, y.Name)
	})
	return st
}

// spoolyStatus übersetzt die Antwort von Spooly beim Anmelden.
func spoolyStatus(s string) string {
	switch s {
	case "neu":
		return "new"
	case "uebernommen":
		return "adopted"
	case "bekannt":
		return "known"
	}
	return ""
}
