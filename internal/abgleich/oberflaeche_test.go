package abgleich

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/blanus-1/spooly-connect/internal/wire"
)

func TestGeraeteZeigtPlaetzeUndDruck(t *testing.T) {
	m := einKopf()
	m["/state"] = "PRINTING"
	m["/job/path"] = "/usb/box.bgcode"
	m["/job/progress"] = 42.5
	m["/job/time_remaining"] = 2460
	b := neueApp(t, m)

	liste := b.app.Geraete()
	if len(liste) != 1 {
		t.Fatalf("Geräte: %+v", liste)
	}
	g := liste[0]
	if g.ID != "device-1" || g.Key != Schluessel("device-1") || g.Name != "Core One" || !g.Online || g.State != "printing" || !g.Measured {
		t.Errorf("Gerät: %+v", g)
	}
	if len(g.Slots) != 1 || g.Slots[0].Nr != 1 || g.Slots[0].Tool != "0" || g.Slots[0].Material != "PLA" || g.Slots[0].Color != "#FF8000" || !g.Slots[0].Active || g.Slots[0].NFC {
		t.Errorf("Plätze: %+v", g.Slots)
	}
	if g.Print == nil || g.Print.File != "box.bgcode" || g.Print.Progress != 42.5 || g.Print.RemainMinutes != 41 || g.Print.Active != 1 {
		t.Errorf("Druck: %+v", g.Print)
	}
}

func TestJobLaeuftUndIstFertig(t *testing.T) {
	b := neueApp(t, einKopf())
	ctx := context.Background()

	if _, ok := b.app.Job("j1"); ok {
		t.Fatal("Job vor dem Start bekannt")
	}
	b.app.jobBeginn("device-1", wire.JobStarted{JobID: "j1", Path: "/usb/box.bgcode"})

	// Der Zähler läuft weiter, wie es Telemetrie täte.
	roh, _ := json.Marshal(2000.0)
	b.app.modelle["device-1"].Dev.State["/tools/0/odometer_e"] = roh
	b.app.modelle["device-1"].Dev.State["/state"] = json.RawMessage(`"PRINTING"`)
	j, ok := b.app.Job("j1")
	if !ok || j.Ended != 0 || j.Printer != "Core One" || j.DeviceID != "device-1" || j.Slot != 1 || j.Grams < 2.9 || j.Grams > 3.1 {
		t.Fatalf("laufend: %+v, %v", j, ok)
	}

	b.host.setzeZaehler("device-1", "0", 2000)
	b.app.jobEnde(ctx, "device-1", wire.JobSettled{JobID: "j1", Path: "/usb/box.bgcode", Started: time.Unix(1765700000, 0), Ended: time.Unix(1765706000, 0), Outcome: "finished"})
	j, ok = b.app.Job("j1")
	if !ok || j.Ended != 1765706000 || j.File != "box.bgcode" || !j.Measured || j.Printer != "Core One" {
		t.Errorf("fertig: %+v, %v", j, ok)
	}
}

func TestJobNurMitPlanIstNichtGemessen(t *testing.T) {
	m := einKopf()
	delete(m, "/tools/0/odometer_id")
	delete(m, "/tools/0/odometer_e")
	b := neueApp(t, m)
	b.host.plan = &wire.PrintInfo{Filaments: []wire.PlanFilament{{Index: 0, FilamentG: 12.5}}}
	b.app.jobBeginn("device-1", wire.JobStarted{JobID: "j1"})
	b.app.jobEnde(context.Background(), "device-1", wire.JobSettled{JobID: "j1", Path: "/local/box.bgcode", Started: time.Unix(1, 0), Ended: time.Unix(100, 0), Outcome: "finished"})

	j, ok := b.app.Job("j1")
	if !ok || j.Measured {
		t.Errorf("Planwert gilt nicht als gemessen: %+v, %v", j, ok)
	}
}

func TestNotizenBleibenBegrenzt(t *testing.T) {
	var l []Notiz
	for i := range merkzahl + 10 {
		l = merkeNotiz(l, Notiz{ID: string(rune('a' + i%26)), Ende: int64(i)})
	}
	if len(l) != merkzahl || l[len(l)-1].Ende != int64(merkzahl+9) {
		t.Errorf("%d Notizen, letzte %+v", len(l), l[len(l)-1])
	}
}
