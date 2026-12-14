// Package verbrauch rechnet aus den Zählern der Drucker aus, wie viel Gramm
// ein Druck von jedem Platz genommen hat.
package verbrauch

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
)

// Platz ist der Zustand eines Platzes (eines Werkzeugs ohne Unterwerkzeuge)
// zu einem Zeitpunkt.
type Platz struct {
	Nr         int
	Werkzeug   string
	Aktiv      bool
	Vorhanden  bool
	Material   string
	Farbe      string
	TagUID     string
	Voll       *float64
	Nominal    *float64
	Verbraucht *float64
	ZaehlerID  *int64
	ZaehlerE   *float64
	ZaehlerG   *float64
}

const (
	pMaterial = "material_package_instance/package/material/abbreviation"
	pArt      = "material_package_instance/package/material/type"
	pFarbe    = "material_package_instance/package/material/primary_color/color_rgba"
	pTag      = "material_package_instance/uuid"
	pVoll     = "material_package_instance/actual_netto_full_weight"
	pNominal  = "material_package_instance/package/nominal_netto_full_weight"
)

// Plaetze liest die Plätze aus dem Zustandsbaum eines Druckers (Pfade wie
// /tools/0.2/odometer_e). Ein Platz ist ein Werkzeug, das keine Unterwerkzeuge
// hat: der Kopf eines Druckers ohne MMU, sonst jeder Slot des Feeders. Die
// Nummern zählen ab 1 in der Reihenfolge der Werkzeuge. Ein ausgeschaltetes
// Werkzeug behält seine Nummer und ist leer.
func Plaetze(zustand map[string]json.RawMessage) []Platz {
	werkzeuge := map[string]map[string]json.RawMessage{}
	for pfad, wert := range zustand {
		rest, ok := strings.CutPrefix(pfad, "/tools/")
		if !ok {
			continue
		}
		id, glied, ok := strings.Cut(rest, "/")
		if !ok || id == "" {
			continue
		}
		if werkzeuge[id] == nil {
			werkzeuge[id] = map[string]json.RawMessage{}
		}
		werkzeuge[id][glied] = wert
	}

	ids := make([]string, 0, len(werkzeuge))
	for id := range werkzeuge {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return werkzeugKleiner(ids[i], ids[j]) })

	var blaetter []string
	for _, id := range ids {
		if strings.Contains(id, ".") {
			continue
		}
		slots := 0
		for _, andere := range ids {
			if kind, ok := strings.CutPrefix(andere, id+"."); ok && !strings.Contains(kind, ".") {
				blaetter = append(blaetter, andere)
				slots++
			}
		}
		if slots == 0 {
			blaetter = append(blaetter, id)
		}
	}

	out := make([]Platz, 0, len(blaetter))
	for i, id := range blaetter {
		out = append(out, lesePlatz(i+1, id, werkzeuge[id]))
	}
	return out
}

// werkzeugKleiner ordnet "2" vor "10" und einen Kopf vor seine Slots.
func werkzeugKleiner(a, b string) bool {
	ta, tb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(ta) && i < len(tb); i++ {
		x, ex := strconv.Atoi(ta[i])
		y, ey := strconv.Atoi(tb[i])
		switch {
		case ex == nil && ey == nil && x != y:
			return x < y
		case (ex != nil || ey != nil) && ta[i] != tb[i]:
			return ta[i] < tb[i]
		}
	}
	return len(ta) < len(tb)
}

func lesePlatz(nr int, id string, m map[string]json.RawMessage) Platz {
	p := Platz{Nr: nr, Werkzeug: id}
	if an, ok := wahr(m["enabled"]); ok && !an {
		return p
	}
	p.Aktiv, _ = wahr(m["active"])
	p.Material = text(m[pMaterial])
	if p.Material == "" {
		p.Material = text(m[pArt])
	}
	p.Farbe = Farbe(text(m[pFarbe]))
	p.TagUID = text(m[pTag])
	p.Vorhanden = p.Material != "" || p.TagUID != ""
	p.Voll = zahl(m[pVoll])
	p.Nominal = zahl(m[pNominal])
	p.Verbraucht = zahl(m["consumed_weight"])
	p.ZaehlerE = zahl(m["odometer_e"])
	p.ZaehlerG = zahl(m["odometer_weight"])
	if z := zahl(m["odometer_id"]); z != nil {
		n := int64(*z)
		p.ZaehlerID = &n
	}
	return p
}

// Farbe macht aus #rrggbb oder #rrggbbaa ein #RRGGBB. Alles andere wird leer.
func Farbe(s string) string {
	if len(s) != 7 && len(s) != 9 || s[0] != '#' {
		return ""
	}
	for _, r := range s[1:] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return ""
		}
	}
	return strings.ToUpper(s[:7])
}

func text(roh json.RawMessage) string {
	var s string
	if len(roh) > 0 {
		_ = json.Unmarshal(roh, &s)
	}
	return s
}

func zahl(roh json.RawMessage) *float64 {
	var f *float64
	if len(roh) > 0 {
		_ = json.Unmarshal(roh, &f)
	}
	return f
}

func wahr(roh json.RawMessage) (wert, da bool) {
	var b *bool
	if len(roh) > 0 {
		_ = json.Unmarshal(roh, &b)
	}
	if b == nil {
		return false, false
	}
	return *b, true
}
