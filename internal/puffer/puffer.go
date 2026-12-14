// Package puffer hält Meldungen an Spooly auf der Platte, bis sie angekommen
// sind. Ohne Internet bleibt nichts liegen, nachgeschickt wird von allein.
package puffer

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"sync"
	"time"

	"github.com/blanus-1/spooly-connect/internal/datei"
)

// Ergebnis sagt dem Puffer, was mit einer Meldung passiert ist.
type Ergebnis int

const (
	// Gesendet: Spooly hat die Meldung angenommen.
	Gesendet Ergebnis = iota
	// Wiederholen: später noch einmal, die Meldung bleibt liegen.
	Wiederholen
	// Verwerfen: Spooly nimmt sie nie an, sie fliegt raus.
	Verwerfen
)

// Standardgrenzen: 5.000 Meldungen, Pause von 5 Sekunden bis 15 Minuten.
const (
	StandardMax = 5000
	PauseKurz   = 5 * time.Second
	PauseLang   = 15 * time.Minute
)

// Meldung ist eine Stand-Meldung, die noch an Spooly muss.
type Meldung struct {
	ID   uint64          `json:"id"`
	Key  string          `json:"key"`
	Body json.RawMessage `json:"body"`
}

type inhalt struct {
	Naechste uint64    `json:"naechste"`
	Liste    []Meldung `json:"liste"`
}

// Puffer ist die Warteschlange. Älteste zuerst.
type Puffer struct {
	pfad string
	max  int
	logf *log.Logger

	mu       sync.Mutex
	liste    []Meldung
	naechste uint64

	neu    chan struct{}
	wecker chan struct{}

	kurz     time.Duration
	lang     time.Duration
	schlafen func(ctx context.Context, d time.Duration, wecker <-chan struct{}) error
}

// Oeffnen lädt den Puffer aus pfad. Gibt es die Datei nicht oder ist sie
// kaputt, geht es leer los. grenze ist die Obergrenze an Meldungen.
func Oeffnen(pfad string, grenze int, logf *log.Logger) *Puffer {
	if logf == nil {
		logf = log.New(os.Stderr, "", 0)
	}
	if grenze <= 0 {
		grenze = StandardMax
	}
	p := &Puffer{pfad: pfad, max: grenze, logf: logf, kurz: PauseKurz, lang: PauseLang}
	p.neu = make(chan struct{}, 1)
	p.wecker = make(chan struct{}, 1)
	p.schlafen = warte

	var in inhalt
	switch err := datei.Lesen(pfad, &in); {
	case err == nil:
		p.liste, p.naechste = in.Liste, in.Naechste
	case !errors.Is(err, os.ErrNotExist):
		logf.Print("puffer: Datei unlesbar, fange leer an")
	}
	return p
}

func warte(ctx context.Context, d time.Duration, wecker <-chan struct{}) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-wecker:
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}

// Laenge sagt, wie viele Meldungen warten.
func (p *Puffer) Laenge() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.liste)
}

// Anhaengen stellt eine Meldung hinten an. Ist der Puffer voll, fliegt die
// älteste raus.
func (p *Puffer) Anhaengen(key string, body json.RawMessage) error {
	p.mu.Lock()
	p.naechste++
	p.liste = append(p.liste, Meldung{ID: p.naechste, Key: key, Body: body})
	if len(p.liste) > p.max {
		p.logf.Print("puffer: Grenze erreicht, älteste Meldung verworfen")
		p.liste = p.liste[len(p.liste)-p.max:]
	}
	err := p.speichern()
	p.mu.Unlock()

	select {
	case p.neu <- struct{}{}:
	default:
	}
	return err
}

// Leeren wirft alles weg, etwa nach dem Trennen.
func (p *Puffer) Leeren() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.liste = nil
	return p.speichern()
}

// Wecken bricht eine Wartepause ab und versucht es sofort noch einmal, etwa
// nach einer neuen Kopplung.
func (p *Puffer) Wecken() {
	select {
	case p.wecker <- struct{}{}:
	default:
	}
}

func (p *Puffer) speichern() error {
	return datei.Schreiben(p.pfad, inhalt{Naechste: p.naechste, Liste: p.liste})
}

func (p *Puffer) erste() (Meldung, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.liste) == 0 {
		return Meldung{}, false
	}
	return p.liste[0], true
}

func (p *Puffer) entfernen(id uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, m := range p.liste {
		if m.ID == id {
			p.liste = append(p.liste[:i:i], p.liste[i+1:]...)
			break
		}
	}
	if err := p.speichern(); err != nil {
		p.logf.Printf("puffer: speichern: %v", err)
	}
}

// Abarbeiten schickt die Meldungen der Reihe nach über senden, bis ctx endet.
// Bei Wiederholen wartet es 5 Sekunden, dann jeweils doppelt so lang bis zu
// 15 Minuten. Ein Erfolg setzt die Pause zurück.
func (p *Puffer) Abarbeiten(ctx context.Context, senden func(context.Context, Meldung) Ergebnis) {
	pause := p.kurz
	for ctx.Err() == nil {
		m, ok := p.erste()
		if !ok {
			select {
			case <-p.neu:
			case <-p.wecker:
			case <-ctx.Done():
			}
			continue
		}

		switch senden(ctx, m) {
		case Gesendet:
			p.entfernen(m.ID)
			pause = p.kurz
		case Verwerfen:
			p.logf.Print("puffer: Meldung verworfen")
			p.entfernen(m.ID)
		default:
			if p.schlafen(ctx, pause, p.wecker) != nil {
				return
			}
			pause = min(pause*2, p.lang)
		}
	}
}
