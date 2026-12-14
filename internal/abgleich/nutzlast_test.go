package abgleich

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Blanus-1/spooly-connect/internal/verbrauch"
	"github.com/Blanus-1/spooly-connect/internal/wire"
)

func TestSchluessel(t *testing.T) {
	if got := Schluessel("device-1"); got != "d55e8492e5bcb383f50817e757a3b4e2" {
		t.Errorf("Schluessel = %s", got)
	}
}

func TestDruckStatus(t *testing.T) {
	for in, want := range map[string]string{"finished": "completed", "cancelled": "cancelled", "failed": "error", "unknown": "unknown", "": "unknown"} {
		if got := druckStatus(in); got != want {
			t.Errorf("druckStatus(%q) = %q, erwartet %q", in, got, want)
		}
	}
}

func TestAuftragMitMessung(t *testing.T) {
	ev := wire.JobSettled{
		JobID:             "j1",
		Path:              "/usb/box.bgcode",
		Started:           time.Unix(1765700000, 0),
		Ended:             time.Unix(1765706000, 0),
		Outcome:           "finished",
		TimePrintingS:     5900,
		TimePrintingKnown: true,
		FilamentUsedMM:    4120,
		FilamentUsedKnown: true,
	}
	plaetze := []verbrauch.Platz{
		{Nr: 1, Material: "PLA", Farbe: "#FF8000", Vorhanden: true},
		{Nr: 2, Material: "PETG", Farbe: "#000000", Vorhanden: true},
	}
	mess := []verbrauch.Messung{
		{Platz: 1, Gramm: 9.8, Quelle: verbrauch.QuelleZaehler},
		{Platz: 2, Gramm: 4.6, Quelle: verbrauch.QuelleZaehler},
	}

	roh, err := json.Marshal(baueAuftrag(ev, plaetze, mess))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"job_id":"j1","filename":"box.bgcode","status":"completed","start_time":1765700000,"end_time":1765706000,"print_duration":5900,` +
		`"filament_used_mm":4120,"metadata":{"filament_type":"PLA;PETG","filament_weight_total_g":14.4,"filament_colors":["#FF8000","#000000"]},` +
		`"gemessen":[{"platz":1,"gramm":9.8,"quelle":"odometer"},{"platz":2,"gramm":4.6,"quelle":"odometer"}]}`
	if string(roh) != want {
		t.Errorf("Auftrag:\n got %s\nwant %s", roh, want)
	}
}

func TestAuftragOhneMessung(t *testing.T) {
	ev := wire.JobSettled{JobID: "j2", DisplayName: "teil.gcode", Started: time.Unix(100, 0), Ended: time.Unix(400, 0), Outcome: "failed"}
	a := baueAuftrag(ev, nil, nil)
	if a.Status != "error" || a.Filename != "teil.gcode" || a.PrintDuration != 300 || a.FilamentUsedMM != nil || a.Metadata != nil || a.Gemessen != nil {
		t.Errorf("Auftrag: %+v", a)
	}
}

func TestAuftragAusHistorie(t *testing.T) {
	if _, ok := auftragAusHistorie(wire.Job{ID: "x"}); ok {
		t.Error("ohne Ende darf kein Druck entstehen")
	}
	ende := time.Unix(2000, 0)
	a, ok := auftragAusHistorie(wire.Job{ID: "x", Path: "/a/b/c.bgcode", Started: time.Unix(1000, 0), Ended: &ende, Outcome: "cancelled"})
	if !ok || a.Filename != "c.bgcode" || a.Status != "cancelled" || a.PrintDuration != 1000 || a.Gemessen != nil {
		t.Errorf("Druck: %+v %v", a, ok)
	}
}

func geraet(state map[string]any) wire.Device {
	d := wire.Device{ID: "device-1", Name: "Core One", Vendor: "Prusa", Model: "COREONE", Firmware: "8.0.2", Serial: "29876543", Connected: true}
	d.State = map[string]json.RawMessage{}
	for k, v := range state {
		roh, _ := json.Marshal(v)
		d.State[k] = roh
	}
	return d
}

func TestStandMMU(t *testing.T) {
	m := map[string]any{"/state": "PRINTING", "/job/path": "/usb/box.bgcode", "/job/progress": 42.5, "/job/time_printing": 1830, "/job/time_remaining": 2460}
	m["/tools/0/feeder/slot_count"] = 5
	m["/tools/0.1/active"] = true
	m["/tools/0.0/material_package_instance/package/material/abbreviation"] = "PLA"
	m["/tools/0.0/material_package_instance/package/material/primary_color/color_rgba"] = "#ff8000"
	m["/tools/0.0/material_package_instance/uuid"] = "tag-1"
	m["/tools/0.0/material_package_instance/actual_netto_full_weight"] = 1000
	m["/tools/0.0/material_package_instance/package/nominal_netto_full_weight"] = 1000
	m["/tools/0.0/consumed_weight"] = 312.4
	m["/tools/0.1/material_package_instance/package/material/abbreviation"] = "PETG"
	for n := 0; n < 5; n++ {
		m["/tools/0."+string(rune('0'+n))+"/type"] = "FFF_FEEDER_SLOT"
	}
	d := geraet(m)
	st := baueStand(d, verbrauch.Plaetze(d.State))

	if st.ToolCount != 5 || len(st.HeadsState) != 5 || st.PrinterState != "printing" || st.Firmware != "8.0.2" {
		t.Fatalf("Stand: %+v", st)
	}
	k := st.HeadsState[0]
	if k.Type != "PLA" || k.Color != "#FF8000" || !k.Exist || k.TagUID != "tag-1" || *k.FullG != 1000 || *k.NominalG != 1000 || *k.ConsumedG != 312.4 {
		t.Errorf("Platz 1: %+v", k)
	}
	if k := st.HeadsState[1]; k.Type != "PETG" || !k.Exist || k.TagUID != "" || k.FullG != nil {
		t.Errorf("Platz 2: %+v", k)
	}
	if k := st.HeadsState[4]; k.Type != "NONE" || k.Exist {
		t.Errorf("leerer Platz: %+v", k)
	}
	l := st.Live
	if l == nil || l.State != "printing" || l.Filename != "box.bgcode" || l.Progress != 42.5 || l.PrintDuration != 1830 || l.RemainMinutes != 41 || l.ActiveHead != 2 {
		t.Errorf("Live: %+v", l)
	}

	roh, _ := json.Marshal(st.HeadsState[4])
	if string(roh) != `{"type":"NONE","exist":false}` {
		t.Errorf("leerer Platz als JSON: %s", roh)
	}
}

func TestStandOffline(t *testing.T) {
	d := geraet(map[string]any{"/state": "IDLE"})
	d.Connected = false
	st := baueStand(d, verbrauch.Plaetze(d.State))
	if st.PrinterState != "offline" || st.Live != nil {
		t.Errorf("Stand: %+v", st)
	}
	// Ohne bekannte Werkzeuge bleibt ein leerer Platz stehen.
	if st.ToolCount != 1 || len(st.HeadsState) != 1 || st.HeadsState[0].Type != "NONE" {
		t.Errorf("Plätze: %+v", st.HeadsState)
	}
}

func TestIstPrusa(t *testing.T) {
	for vendor, want := range map[string]bool{"Prusa": true, "Prusa Research": true, "": true, "Klipper": false, "Bambu Lab": false} {
		if got := istPrusa(wire.Device{Vendor: vendor}); got != want {
			t.Errorf("istPrusa(%q) = %v", vendor, got)
		}
	}
}

func TestDruckerNutzlast(t *testing.T) {
	d := geraet(nil)
	roh, _ := json.Marshal(drucker(d))
	want := `{"key":"` + Schluessel("device-1") + `","name":"Core One","hostname":null,"firmware":"8.0.2","model":"COREONE","serial":"29876543"}`
	if string(roh) != want {
		t.Errorf("Drucker: %s", roh)
	}
}
