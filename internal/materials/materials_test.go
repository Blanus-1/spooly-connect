package materials

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/blanus-1/spooly-connect/internal/wire"
)

type fakeRouter struct {
	seiten  []string
	status  int
	fehler  error
	aufrufe []string
}

func (f *fakeRouter) CallRoute(_ context.Context, module, methode, pfad, query string) (wire.RouteAnswer, error) {
	f.aufrufe = append(f.aufrufe, module+" "+methode+" "+pfad+"?"+query)
	if f.fehler != nil {
		return wire.RouteAnswer{}, f.fehler
	}
	q, _ := url.ParseQuery(query)
	i := 0
	if q.Get("offset") != "0" {
		i = 1
	}
	status := f.status
	if status == 0 {
		status = 200
	}
	return wire.RouteAnswer{Status: status, Body: []byte(f.seiten[min(i, len(f.seiten)-1)])}, nil
}

func TestLesenOrdnetUndWandeltUm(t *testing.T) {
	f := &fakeRouter{seiten: []string{
		`{"spools":[
			{"id":1,"uuid":"u-1","source":"manual","material_name":"Galaxy Black","brand_name":"Prusament","type":"PLA","color_rgba":"#2b2a33ff","density":1.24,"diameter_um":1750,"full_weight_g":1000,"remaining_weight_g":300,"location":"Regal","notes":" ","tool":null},
			{"id":2,"uuid":"tag-2","source":"printer","material_name":"Jet Black","brand_name":"Prusament","type":"PETG","color_rgba":"","remaining_weight_g":845,"location":"","notes":"Test","tool":{"device_id":"dev1","tool_id":"0.1","gone":false}},
			{"id":3,"uuid":"u-3","source":"manual","material_name":"Alt","brand_name":"X","type":"PLA","remaining_weight_g":50,"archived_at":"2026-01-01T00:00:00Z","tool":null}
		],"total":4,"next":3}`,
		`{"spools":[{"id":4,"uuid":"u-4","source":"manual","material_name":"Orange","brand_name":"Prusament","type":"PLA","remaining_weight_g":900,"tool":{"device_id":"fremd","tool_id":"0","gone":false}}],"total":4}`,
	}}
	platz := func(geraet, werkzeug string) (string, int, bool) {
		if geraet == "dev1" && werkzeug == "0.1" {
			return "key1", 2, true
		}
		return "", 0, false
	}
	b, err := Lesen(context.Background(), f, platz)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Spulen) != 3 || b.Gekuerzt {
		t.Fatalf("Spulen: %+v", b.Spulen)
	}
	// Erst die Spule im Drucker, dann nach Rest absteigend, Archiviertes fehlt.
	if b.Spulen[0].MaterialsID != "tag-2" || b.Spulen[1].MaterialsID != "u-4" || b.Spulen[2].MaterialsID != "u-1" {
		t.Errorf("Reihenfolge: %s %s %s", b.Spulen[0].MaterialsID, b.Spulen[1].MaterialsID, b.Spulen[2].MaterialsID)
	}
	im := b.Spulen[0]
	if im.TagUID == nil || *im.TagUID != "tag-2" || im.PrinterKey == nil || *im.PrinterKey != "key1" || im.Platz == nil || *im.Platz != 2 || im.Color != nil {
		t.Errorf("Spule im Drucker: %+v", im)
	}
	u1 := b.Spulen[2]
	if u1.TagUID != nil || u1.Color == nil || *u1.Color != "#2B2A33" || u1.DiameterMM == nil || *u1.DiameterMM != 1.75 || u1.Location == nil || u1.Note != nil || u1.Material != "PLA" {
		t.Errorf("Spule im Regal: %+v", u1)
	}
	if b.Spulen[1].Platz != nil {
		t.Errorf("Drucker ohne Zuordnung bekommt keinen Platz: %+v", b.Spulen[1])
	}
	if len(f.aufrufe) != 2 || f.aufrufe[0] != Modul+" GET /spools?limit=100&offset=0" {
		t.Errorf("Aufrufe: %v", f.aufrufe)
	}
}

func TestLesenKuerztAufDieGrenze(t *testing.T) {
	var zeilen []string
	for i := range MaxSpulen + 5 {
		zeilen = append(zeilen, `{"id":`+strconv.Itoa(i+1)+`,"uuid":"u`+strconv.Itoa(i)+`","remaining_weight_g":1}`)
	}
	f := &fakeRouter{seiten: []string{`{"spools":[` + strings.Join(zeilen, ",") + `],"total":505}`}}
	b, err := Lesen(context.Background(), f, nil)
	if err != nil || len(b.Spulen) != MaxSpulen || !b.Gekuerzt {
		t.Errorf("%d Spulen, gekürzt %v, %v", len(b.Spulen), b.Gekuerzt, err)
	}
}

func TestNichtDa(t *testing.T) {
	for _, f := range []*fakeRouter{
		{fehler: &wire.RPCError{Code: 3004, Message: "Modul nicht installiert"}},
		{status: 404, seiten: []string{`{}`}},
		{status: 403, seiten: []string{`{}`}},
	} {
		if _, err := Lesen(context.Background(), f, nil); !errors.Is(err, ErrNichtDa) {
			t.Errorf("%+v: %v", f, err)
		}
	}
	f := &fakeRouter{status: 500, seiten: []string{`{}`}}
	if _, err := Lesen(context.Background(), f, nil); err == nil || errors.Is(err, ErrNichtDa) {
		t.Errorf("500 ist ein Fehler, aber nicht fehlendes Materials: %v", err)
	}
}
