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

func TestJobKenntNurDenLaufenden(t *testing.T) {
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
	if !ok || j.DeviceID != "device-1" || j.Slot != 1 || j.Grams < 2.9 || j.Grams > 3.1 {
		t.Fatalf("laufend: %+v, %v", j, ok)
	}

	b.host.setzeZaehler("device-1", "0", 2000)
	b.app.jobEnde(ctx, "device-1", wire.JobSettled{JobID: "j1", Path: "/usb/box.bgcode", Started: time.Unix(1765700000, 0), Ended: time.Unix(1765706000, 0), Outcome: "finished"})
	if _, ok := b.app.Job("j1"); ok {
		t.Error("beendeter Druck wird als laufend gemeldet")
	}
}
