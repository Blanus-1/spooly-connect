package verbrauch

import (
	"math"
	"strings"
)

// Quellen einer Messung, wie sie der Vertrag mit Spooly nennt.
const (
	QuelleZaehler = "odometer"
	QuelleTag     = "tag"
	QuellePlan    = "plan"
)

// Messpunkt sind die Zähler eines Platzes beim Druckbeginn.
type Messpunkt struct {
	Material   string   `json:"material,omitempty"`
	TagUID     string   `json:"tag_uid,omitempty"`
	Verbraucht *float64 `json:"verbraucht,omitempty"`
	ZaehlerID  *int64   `json:"zaehler_id,omitempty"`
	ZaehlerE   *float64 `json:"zaehler_e,omitempty"`
	ZaehlerG   *float64 `json:"zaehler_g,omitempty"`
}

// Lauf ist ein laufender Druck mit den Zählern vom Start. Er wird im
// Datenordner mitgeschrieben, damit ein Neustart des Moduls ihn nicht vergisst.
type Lauf struct {
	JobID string            `json:"job_id"`
	Start map[int]Messpunkt `json:"start"`

	// Plan sind die Plan-Gramm je Platz laut Datei, falls sie beim Start lesbar waren.
	Plan map[int]float64 `json:"plan,omitempty"`
}

// Messung ist der Verbrauch eines Platzes in einem Druck.
type Messung struct {
	Platz  int
	Gramm  float64
	Quelle string
}

// Beginn merkt sich die Zähler aller Plätze beim Start eines Drucks.
func Beginn(jobID string, plaetze []Platz) *Lauf {
	l := &Lauf{JobID: jobID, Start: map[int]Messpunkt{}}
	for _, p := range plaetze {
		l.Start[p.Nr] = Messpunkt{
			Material:   p.Material,
			TagUID:     p.TagUID,
			Verbraucht: p.Verbraucht,
			ZaehlerID:  p.ZaehlerID,
			ZaehlerE:   p.ZaehlerE,
			ZaehlerG:   p.ZaehlerG,
		}
	}
	return l
}

// Ende bildet je Platz die Differenz der Zähler. Plätze, die nichts
// verbraucht haben, fehlen im Ergebnis. Wo sich nichts messen lässt (Zähler
// zurückgesetzt, anderer Tag, kein Zähler), gilt der Planwert aus plan
// (Platz auf Gramm), falls es einen gibt. Das Ergebnis ist nach Platz sortiert.
func (l *Lauf) Ende(plaetze []Platz, plan map[int]float64) []Messung {
	var out []Messung
	for _, p := range plaetze {
		start, hatStart := l.Start[p.Nr]
		if hatStart {
			if gramm, quelle, ok := messen(start, p); ok {
				if gramm > 0 {
					out = append(out, Messung{Platz: p.Nr, Gramm: gramm, Quelle: quelle})
				}
				continue
			}
		}
		if g := plan[p.Nr]; g > 0 {
			out = append(out, Messung{Platz: p.Nr, Gramm: runden(g), Quelle: QuellePlan})
		}
	}
	return out
}

// messen vergleicht Start und Ende eines Platzes. ok ist falsch, wenn die
// beiden Stände nicht zusammenpassen.
func messen(a Messpunkt, e Platz) (gramm float64, quelle string, ok bool) {
	// Mit NFC-Tag zählt das Tag: verbrauchtes Gewicht der ganzen Spule.
	if a.TagUID != "" && a.TagUID == e.TagUID && a.Verbraucht != nil && e.Verbraucht != nil {
		if d := *e.Verbraucht - *a.Verbraucht; d >= 0 {
			return runden(d), QuelleTag, true
		}
	}
	// Eine andere odometer_id oder ein kleinerer Wert heißt: Zähler wurde
	// zurückgesetzt, die Differenz taugt nichts.
	if a.ZaehlerID == nil || e.ZaehlerID == nil || *a.ZaehlerID != *e.ZaehlerID {
		return 0, "", false
	}
	if a.ZaehlerG != nil && e.ZaehlerG != nil {
		if d := *e.ZaehlerG - *a.ZaehlerG; d >= 0 {
			return runden(d), QuelleZaehler, true
		}
		return 0, "", false
	}
	if a.ZaehlerE != nil && e.ZaehlerE != nil {
		if d := *e.ZaehlerE - *a.ZaehlerE; d >= 0 {
			return runden(Gramm(e.Material, d)), QuelleZaehler, true
		}
	}
	return 0, "", false
}

func runden(g float64) float64 {
	return math.Round(g*100) / 100
}

// Dichten in g/cm³. Was hier fehlt, rechnen wir wie PLA.
var dichten = map[string]float64{
	"PLA":   1.24,
	"PETG":  1.27,
	"PET":   1.27,
	"PCTG":  1.23,
	"ABS":   1.04,
	"ASA":   1.07,
	"HIPS":  1.04,
	"TPU":   1.21,
	"FLEX":  1.21,
	"PC":    1.20,
	"PA":    1.14,
	"NYLON": 1.14,
	"PVA":   1.23,
	"PP":    0.90,
}

const durchmesser = 1.75

// Gramm rechnet Millimeter Filament (1,75 mm) in Gramm um.
func Gramm(material string, mm float64) float64 {
	dichte, ok := dichten[strings.ToUpper(strings.TrimSpace(material))]
	if !ok {
		dichte = dichten["PLA"]
	}
	radius := durchmesser / 2
	kubikmm := math.Pi * radius * radius * mm
	return kubikmm / 1000 * dichte
}
