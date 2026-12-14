package verbrauch

import (
	"encoding/json"
	"math"
	"testing"
)

func fp(x float64) *float64 {
	return &x
}

func ip(x int64) *int64 {
	return &x
}

func nah(a, b float64) bool {
	return math.Abs(a-b) < 0.01
}

func platz(nr int, mat string, id int64, e float64) Platz {
	return Platz{Nr: nr, Material: mat, ZaehlerID: ip(id), ZaehlerE: fp(e)}
}

func TestNormalerDruck(t *testing.T) {
	start := []Platz{platz(1, "PLA", 7, 1000)}
	l := Beginn("job", start)
	// 1000 mm PLA sind rund 2,98 g.
	got := l.Ende([]Platz{platz(1, "PLA", 7, 2000)}, nil)
	if len(got) != 1 || got[0].Platz != 1 || got[0].Quelle != QuelleZaehler || !nah(got[0].Gramm, 2.98) {
		t.Fatalf("got %+v", got)
	}
}

func TestGewichtVorLaenge(t *testing.T) {
	a := platz(1, "PLA", 7, 0)
	a.ZaehlerG = fp(10)
	l := Beginn("job", []Platz{a})
	e := platz(1, "PLA", 7, 5000)
	e.ZaehlerG = fp(25.5)
	got := l.Ende([]Platz{e}, nil)
	if len(got) != 1 || !nah(got[0].Gramm, 15.5) || got[0].Quelle != QuelleZaehler {
		t.Fatalf("got %+v", got)
	}
}

func TestNeustartKleinerWert(t *testing.T) {
	l := Beginn("job", []Platz{platz(1, "PLA", 7, 5000)})
	// Gleiche id, aber der Wert ist kleiner: Zähler wurde zurückgesetzt.
	if got := l.Ende([]Platz{platz(1, "PLA", 7, 300)}, nil); len(got) != 0 {
		t.Fatalf("ohne Plan darf nichts gemeldet werden: %+v", got)
	}
	// Mit Planwert greift der Rückfall.
	got := l.Ende([]Platz{platz(1, "PLA", 7, 300)}, map[int]float64{1: 12.4})
	if len(got) != 1 || got[0].Quelle != QuellePlan || !nah(got[0].Gramm, 12.4) {
		t.Fatalf("Plan: %+v", got)
	}
}

func TestNeueZaehlerID(t *testing.T) {
	l := Beginn("job", []Platz{platz(1, "PLA", 7, 5000)})
	// Neue id, Wert größer: trotzdem Neustart, nichts messbar.
	if got := l.Ende([]Platz{platz(1, "PLA", 8, 9000)}, nil); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestKeineZaehler(t *testing.T) {
	ohne := Platz{Nr: 1, Material: "PLA"}
	l := Beginn("job", []Platz{ohne})
	if got := l.Ende([]Platz{ohne}, nil); len(got) != 0 {
		t.Fatalf("ältere Firmware ohne Plan: %+v", got)
	}
	if got := l.Ende([]Platz{ohne}, map[int]float64{1: 4}); len(got) != 1 || got[0].Quelle != QuellePlan {
		t.Fatalf("Plan: %+v", got)
	}
}

func TestUngenutzterPlatzBleibtLeer(t *testing.T) {
	l := Beginn("job", []Platz{platz(1, "PLA", 7, 100)})
	// Zähler unverändert: gemessen null Gramm, der Plan darf das nicht überschreiben.
	if got := l.Ende([]Platz{platz(1, "PLA", 7, 100)}, map[int]float64{1: 9}); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestAbbruchZaehltWasGefloss(t *testing.T) {
	l := Beginn("job", []Platz{platz(1, "PETG", 7, 0)})
	got := l.Ende([]Platz{platz(1, "PETG", 7, 120)}, nil)
	if len(got) != 1 || !nah(got[0].Gramm, Gramm("PETG", 120)) {
		t.Fatalf("got %+v", got)
	}
}

func TestMMUWechselMittenImDruck(t *testing.T) {
	start := []Platz{platz(1, "PLA", 1, 100), platz(2, "PETG", 2, 50), platz(3, "ASA", 3, 0), platz(4, "PLA", 4, 0), platz(5, "PLA", 5, 0)}
	l := Beginn("job", start)
	// Slot 1 und 2 wurden benutzt, Slot 3 wurde nur geladen und wieder
	// entladen, Slot 4 hat einen neuen Zähler, Slot 5 blieb unberührt.
	ende := []Platz{platz(1, "PLA", 1, 600), platz(2, "PETG", 2, 350), platz(3, "ASA", 3, 0), platz(4, "PLA", 99, 40), platz(5, "PLA", 5, 0)}
	got := l.Ende(ende, nil)
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	if got[0].Platz != 1 || !nah(got[0].Gramm, Gramm("PLA", 500)) {
		t.Errorf("Slot 1: %+v", got[0])
	}
	if got[1].Platz != 2 || !nah(got[1].Gramm, Gramm("PETG", 300)) {
		t.Errorf("Slot 2: %+v", got[1])
	}
}

func TestNFCZaehltVorOdometer(t *testing.T) {
	a := platz(1, "PLA", 7, 0)
	a.TagUID = "uuid-1"
	a.Verbraucht = fp(100)
	l := Beginn("job", []Platz{a})

	e := platz(1, "PLA", 7, 10000)
	e.TagUID = "uuid-1"
	e.Verbraucht = fp(136.4)
	got := l.Ende([]Platz{e}, nil)
	if len(got) != 1 || got[0].Quelle != QuelleTag || !nah(got[0].Gramm, 36.4) {
		t.Fatalf("got %+v", got)
	}

	// Spule getauscht: anderes Tag, dann zählt der Zähler.
	e.TagUID = "uuid-2"
	got = l.Ende([]Platz{e}, nil)
	if len(got) != 1 || got[0].Quelle != QuelleZaehler {
		t.Fatalf("anderes Tag: %+v", got)
	}

	// Tag zurückgeschrieben (kleiner als vorher): auch dann der Zähler.
	e.TagUID = "uuid-1"
	e.Verbraucht = fp(5)
	got = l.Ende([]Platz{e}, nil)
	if len(got) != 1 || got[0].Quelle != QuelleZaehler {
		t.Fatalf("Tag kleiner: %+v", got)
	}
}

func TestLaufUeberlebtNeustart(t *testing.T) {
	l := Beginn("job", []Platz{platz(1, "PLA", 7, 100)})
	roh, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	var zurueck Lauf
	if err := json.Unmarshal(roh, &zurueck); err != nil {
		t.Fatal(err)
	}
	got := zurueck.Ende([]Platz{platz(1, "PLA", 7, 1100)}, nil)
	if len(got) != 1 || !nah(got[0].Gramm, 2.98) {
		t.Fatalf("got %+v", got)
	}
}

func zustand(m map[string]any) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for k, v := range m {
		roh, _ := json.Marshal(v)
		out[k] = roh
	}
	return out
}

func TestPlaetzeEinKopf(t *testing.T) {
	m := map[string]any{}
	m["/state"] = "PRINTING"
	m["/tools/0/active"] = true
	m["/tools/0/odometer_id"] = 4
	m["/tools/0/odometer_e"] = 1234.5
	m["/tools/0/consumed_weight"] = 80.5
	m["/tools/0/material_package_instance/uuid"] = "u-1"
	m["/tools/0/material_package_instance/package/material/abbreviation"] = "PLA"
	m["/tools/0/material_package_instance/package/material/primary_color/color_rgba"] = "#ff8000ff"
	m["/tools/0/material_package_instance/actual_netto_full_weight"] = 1000
	m["/tools/0/material_package_instance/package/nominal_netto_full_weight"] = nil

	got := Plaetze(zustand(m))
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	p := got[0]
	if p.Nr != 1 || !p.Aktiv || !p.Vorhanden || p.Material != "PLA" || p.Farbe != "#FF8000" || p.TagUID != "u-1" {
		t.Errorf("Platz: %+v", p)
	}
	if p.ZaehlerID == nil || *p.ZaehlerID != 4 || p.ZaehlerE == nil || *p.ZaehlerE != 1234.5 {
		t.Errorf("Zähler: %+v", p)
	}
	if p.Verbraucht == nil || *p.Verbraucht != 80.5 || p.Voll == nil || *p.Voll != 1000 || p.Nominal != nil {
		t.Errorf("Gewichte: %+v", p)
	}
}

func TestPlaetzeMMU(t *testing.T) {
	m := map[string]any{"/tools/0/feeder/slot_count": 5, "/tools/0/active": true}
	for n := 0; n < 5; n++ {
		m["/tools/0."+string(rune('0'+n))+"/type"] = "FFF_FEEDER_SLOT"
	}
	m["/tools/0.1/material_package_instance/package/material/abbreviation"] = "PETG"
	m["/tools/0.4/enabled"] = false
	got := Plaetze(zustand(m))
	if len(got) != 5 {
		t.Fatalf("5 Slots erwartet, got %d", len(got))
	}
	for n, p := range got {
		if p.Nr != n+1 || p.Werkzeug != "0."+string(rune('0'+n)) {
			t.Errorf("Slot %d: %+v", n, p)
		}
	}
	if got[1].Material != "PETG" || !got[1].Vorhanden || got[0].Vorhanden || got[4].Vorhanden {
		t.Errorf("Belegung: %+v", got)
	}
}

func TestPlaetzeXLUndReihenfolge(t *testing.T) {
	m := map[string]any{}
	for _, id := range []string{"0", "1", "2", "10", "3"} {
		m["/tools/"+id+"/type"] = "FFF_PRINT_HEAD"
	}
	m["/tools/10/material_package_instance/package/material/abbreviation"] = "ABS"
	got := Plaetze(zustand(m))
	reihe := ""
	for _, p := range got {
		reihe += p.Werkzeug + ","
	}
	if reihe != "0,1,2,3,10," || got[4].Nr != 5 || got[4].Material != "ABS" {
		t.Errorf("Reihenfolge %s, %+v", reihe, got)
	}
}

func TestFarbe(t *testing.T) {
	for in, want := range map[string]string{"#ff8000": "#FF8000", "#FF8000AA": "#FF8000", "ff8000": "", "#xyz123": "", "": "", "#12345": ""} {
		if got := Farbe(in); got != want {
			t.Errorf("Farbe(%q) = %q, erwartet %q", in, got, want)
		}
	}
}

func TestGramm(t *testing.T) {
	if !nah(Gramm("PLA", 1000), 2.98) {
		t.Errorf("PLA: %v", Gramm("PLA", 1000))
	}
	if Gramm("Unbekannt", 1000) != Gramm("PLA", 1000) {
		t.Error("Unbekanntes Material soll wie PLA zählen")
	}
}
