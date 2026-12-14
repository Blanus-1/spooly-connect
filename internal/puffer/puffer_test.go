package puffer

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func neu(t *testing.T) (*Puffer, string) {
	t.Helper()
	pfad := filepath.Join(t.TempDir(), "puffer.json")
	p := Oeffnen(pfad, 0, nil)
	return p, pfad
}

func koerper(s string) json.RawMessage {
	return json.RawMessage(`{"n":"` + s + `"}`)
}

func TestOfflineBleibtLiegenMitWachsenderPause(t *testing.T) {
	p, _ := neu(t)
	var pausen []time.Duration
	p.schlafen = func(_ context.Context, d time.Duration, _ <-chan struct{}) error {
		pausen = append(pausen, d)
		return nil
	}
	if err := p.Anhaengen("k", koerper("a")); err != nil {
		t.Fatal(err)
	}

	ctx, stop := context.WithCancel(context.Background())
	aufrufe := 0
	p.Abarbeiten(ctx, func(context.Context, Meldung) Ergebnis {
		aufrufe++
		if aufrufe == 12 {
			stop()
		}
		return Wiederholen
	})

	if p.Laenge() != 1 {
		t.Fatalf("Meldung weg: %d", p.Laenge())
	}
	// 5 s, 10 s, 20 s ... gedeckelt bei 15 min.
	if pausen[0] != 5*time.Second || pausen[1] != 10*time.Second || pausen[2] != 20*time.Second {
		t.Errorf("Pausen %v", pausen[:3])
	}
	if last := pausen[len(pausen)-1]; last != 15*time.Minute {
		t.Errorf("letzte Pause %v", last)
	}
}

func TestWiederanlaufNachNeustart(t *testing.T) {
	p, pfad := neu(t)
	for _, s := range []string{"a", "b", "c"} {
		if err := p.Anhaengen("k", koerper(s)); err != nil {
			t.Fatal(err)
		}
	}

	// Neustart: neue Instanz auf derselben Datei, älteste zuerst.
	p2 := Oeffnen(pfad, 0, nil)
	if p2.Laenge() != 3 {
		t.Fatalf("nach Neustart %d", p2.Laenge())
	}
	var reihe []string
	ctx, stop := context.WithCancel(context.Background())
	p2.Abarbeiten(ctx, func(_ context.Context, m Meldung) Ergebnis {
		reihe = append(reihe, string(m.Body))
		if len(reihe) == 3 {
			stop()
		}
		return Gesendet
	})
	if len(reihe) != 3 || reihe[0] != `{"n":"a"}` || reihe[2] != `{"n":"c"}` {
		t.Errorf("Reihenfolge %v", reihe)
	}
	if p2.Laenge() != 0 {
		t.Errorf("noch %d übrig", p2.Laenge())
	}
	// Die Datei ist auch leer, ein dritter Start findet nichts.
	if Oeffnen(pfad, 0, nil).Laenge() != 0 {
		t.Error("gesendete Meldungen kamen zurück")
	}
}

func TestVerwerfenUndWeiter(t *testing.T) {
	p, _ := neu(t)
	_ = p.Anhaengen("k", koerper("zu-gross"))
	_ = p.Anhaengen("k", koerper("ok"))

	var gesehen []string
	ctx, stop := context.WithCancel(context.Background())
	p.Abarbeiten(ctx, func(_ context.Context, m Meldung) Ergebnis {
		gesehen = append(gesehen, string(m.Body))
		if len(gesehen) == 2 {
			stop()
			return Gesendet
		}
		return Verwerfen
	})
	if len(gesehen) != 2 || p.Laenge() != 0 {
		t.Errorf("gesehen %v, übrig %d", gesehen, p.Laenge())
	}
}

func TestGrenzeWirftAelteste(t *testing.T) {
	pfad := filepath.Join(t.TempDir(), "p.json")
	p := Oeffnen(pfad, 3, nil)
	for _, s := range []string{"1", "2", "3", "4", "5"} {
		_ = p.Anhaengen("k", koerper(s))
	}
	if p.Laenge() != 3 {
		t.Fatalf("Laenge %d", p.Laenge())
	}
	if m, _ := p.erste(); string(m.Body) != `{"n":"3"}` {
		t.Errorf("älteste ist %s", m.Body)
	}
}

func TestLeerenUndKaputteDatei(t *testing.T) {
	p, pfad := neu(t)
	_ = p.Anhaengen("k", koerper("a"))
	if err := p.Leeren(); err != nil || Oeffnen(pfad, 0, nil).Laenge() != 0 {
		t.Fatalf("Leeren: %v", err)
	}

	if err := writeDatei(pfad, "das ist kein JSON"); err != nil {
		t.Fatal(err)
	}
	if Oeffnen(pfad, 0, nil).Laenge() != 0 {
		t.Error("kaputte Datei soll leer starten")
	}
}

func TestNeueMeldungWecktDenLeerlauf(t *testing.T) {
	p, _ := neu(t)
	ctx, stop := context.WithCancel(context.Background())
	fertig := make(chan struct{})
	go func() {
		p.Abarbeiten(ctx, func(context.Context, Meldung) Ergebnis {
			stop()
			return Gesendet
		})
		close(fertig)
	}()
	_ = p.Anhaengen("k", koerper("a"))
	select {
	case <-fertig:
	case <-time.After(10 * time.Second):
		t.Fatal("Abarbeiten wurde nicht geweckt")
	}
}
