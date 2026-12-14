// Package materials liest den Bestand von Prusas Erweiterung Materials über
// routes.call und macht daraus die Spulen für die Übernahme in Spooly.
package materials

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/blanus-1/spooly-connect/internal/wire"
)

// Modul ist der Namensraum von Materials.
const Modul = "com.github.aux.prusa3d.materials"

// MaxSpulen ist die Höchstzahl Spulen je Aufruf an Spooly (Vertrag Abschnitt 4).
const MaxSpulen = 500

const seite = 100

// ErrNichtDa heißt: Materials ist nicht installiert oder darf nicht gelesen
// werden.
var ErrNichtDa = errors.New("materials: nicht erreichbar")

// Router ist der Aufruf an ein anderes Modul.
type Router interface {
	CallRoute(ctx context.Context, module, method, path, query string) (wire.RouteAnswer, error)
}

// Platz sagt, in welchem Drucker und auf welchem Platz ein Werkzeug von
// Connect in Spooly liegt.
type Platz func(geraeteID, werkzeug string) (key string, nr int, ok bool)

// Spule ist eine Spule aus Materials in der Form des Vertrags (Abschnitt 4).
type Spule struct {
	MaterialsID string   `json:"materials_id"`
	Material    string   `json:"material"`
	Brand       string   `json:"brand"`
	Name        string   `json:"name"`
	Color       *string  `json:"color"`
	DiameterMM  *float64 `json:"diameter_mm"`
	Density     *float64 `json:"density"`
	FullG       *float64 `json:"full_g"`
	RemainingG  float64  `json:"remaining_g"`
	Location    *string  `json:"location"`
	Note        *string  `json:"note"`
	TagUID      *string  `json:"tag_uid"`
	PrinterKey  *string  `json:"printer_key"`
	Platz       *int     `json:"platz"`
}

// Bestand ist das Ergebnis von Lesen.
type Bestand struct {
	Spulen []Spule

	// Gekuerzt ist wahr, wenn Materials mehr als MaxSpulen Spulen hat.
	Gekuerzt bool
}

type spuleRoh struct {
	ID         int      `json:"id"`
	UUID       string   `json:"uuid"`
	Source     string   `json:"source"`
	Name       string   `json:"material_name"`
	Brand      string   `json:"brand_name"`
	Type       string   `json:"type"`
	Color      string   `json:"color_rgba"`
	Density    *float64 `json:"density"`
	DiameterUM *float64 `json:"diameter_um"`
	FullG      *float64 `json:"full_weight_g"`
	RemainingG float64  `json:"remaining_weight_g"`
	Location   string   `json:"location"`
	Notes      string   `json:"notes"`
	Archived   *string  `json:"archived_at"`
	Tool       *toolRoh `json:"tool"`
}

type toolRoh struct {
	DeviceID string `json:"device_id"`
	ToolID   string `json:"tool_id"`
	Gone     bool   `json:"gone"`
}

// Lesen holt alle Spulen im Lager von Materials. Spulen in einem Drucker, den
// Spooly kennt, kommen zuerst und tragen Drucker und Platz, danach folgt der
// Rest nach Restgewicht absteigend, wie es die Übernahme bei "nur was passt"
// ebenfalls ordnet.
func Lesen(ctx context.Context, r Router, platz Platz) (Bestand, error) {
	var roh []spuleRoh
	offset := 0
	for {
		var s struct {
			Spools []spuleRoh `json:"spools"`
			Total  int        `json:"total"`
			Next   *int       `json:"next"`
		}
		q := url.Values{"limit": {strconv.Itoa(seite)}, "offset": {strconv.Itoa(offset)}}
		if err := rufen(ctx, r, "/spools", q.Encode(), &s); err != nil {
			return Bestand{}, err
		}
		roh = append(roh, s.Spools...)
		if s.Next == nil || len(s.Spools) == 0 || *s.Next <= offset {
			break
		}
		offset = *s.Next
	}

	spulen := make([]Spule, 0, len(roh))
	for _, x := range roh {
		if x.Archived != nil {
			continue
		}
		spulen = append(spulen, umwandeln(x, platz))
	}
	sort.SliceStable(spulen, func(i, j int) bool {
		a, b := spulen[i], spulen[j]
		if (a.Platz != nil) != (b.Platz != nil) {
			return a.Platz != nil
		}
		return a.RemainingG > b.RemainingG
	})
	b := Bestand{Spulen: spulen}
	if len(spulen) > MaxSpulen {
		b.Spulen, b.Gekuerzt = spulen[:MaxSpulen], true
	}
	return b, nil
}

func umwandeln(x spuleRoh, platz Platz) Spule {
	id := x.UUID
	if id == "" {
		id = strconv.Itoa(x.ID)
	}
	s := Spule{
		MaterialsID: id,
		Material:    x.Type,
		Brand:       x.Brand,
		Name:        x.Name,
		Color:       farbe(x.Color),
		Density:     x.Density,
		FullG:       x.FullG,
		RemainingG:  x.RemainingG,
		Location:    leerAlsNil(x.Location),
		Note:        leerAlsNil(x.Notes),
	}
	if x.DiameterUM != nil && *x.DiameterUM > 0 {
		mm := *x.DiameterUM / 1000
		s.DiameterMM = &mm
	}
	// Bei einer Spule, die der Drucker über den Tag gemeldet hat, ist die uuid
	// die des Tags.
	if x.Source == "printer" && x.UUID != "" {
		s.TagUID = &x.UUID
	}
	if x.Tool != nil && !x.Tool.Gone && platz != nil {
		if key, nr, ok := platz(x.Tool.DeviceID, x.Tool.ToolID); ok {
			s.PrinterKey, s.Platz = &key, &nr
		}
	}
	return s
}

func leerAlsNil(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}

// farbe macht aus #rrggbbaa ein #RRGGBB, alles andere wird nil.
func farbe(s string) *string {
	if len(s) != 7 && len(s) != 9 || s[0] != '#' {
		return nil
	}
	f := strings.ToUpper(s[:7])
	return &f
}

func rufen(ctx context.Context, r Router, pfad, query string, out any) error {
	a, err := r.CallRoute(ctx, Modul, http.MethodGet, pfad, query)
	if err != nil {
		var rpc *wire.RPCError
		if errors.As(err, &rpc) {
			return fmt.Errorf("%w: %s", ErrNichtDa, rpc.Message)
		}
		return err
	}
	switch {
	case a.Status == http.StatusNotFound || a.Status == http.StatusForbidden || a.Status == http.StatusBadGateway || a.Status == http.StatusServiceUnavailable:
		return fmt.Errorf("%w: http %d", ErrNichtDa, a.Status)
	case a.Status < 200 || a.Status > 299:
		return fmt.Errorf("materials: http %d", a.Status)
	}
	return json.Unmarshal(a.Body, out)
}
