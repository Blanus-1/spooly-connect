package abgleich

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/blanus-1/spooly-connect/internal/spooly"
	"github.com/blanus-1/spooly-connect/internal/verbrauch"
	"github.com/blanus-1/spooly-connect/internal/wire"
)

func (a *App) nachholenAlle(ctx context.Context) {
	a.mu.Lock()
	ids := make([]string, 0, len(a.z.Geraete))
	for id := range a.z.Geraete {
		ids = append(ids, id)
	}
	a.mu.Unlock()

	slices.Sort(ids)
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		a.nachholen(ctx, id)
	}
}

// nachholen holt beendete Drucke, die wir nicht live gesehen haben: beim
// ersten Mal nach der Kopplung die der letzten 30 Tage, danach alles seit dem
// letzten bekannten Druck. Verbrauchswerte gibt es dafür nicht, Spooly rechnet
// mit den Millimetern. Geschickt wird in Stapeln zu 50.
func (a *App) nachholen(ctx context.Context, id string) {
	if !a.sp.Gekoppelt() {
		return
	}
	a.mu.Lock()
	g, m := a.z.Geraete[id], a.modelle[id]
	if g == nil || m == nil {
		a.mu.Unlock()
		return
	}
	von := a.jetzt().Add(-historieTage * 24 * time.Hour)
	if g.HistorieOK {
		if t := time.Unix(g.HistorieBis, 0); t.After(von) {
			von = t
		}
	}
	bekannt := slices.Clone(g.Bekannt)
	key := g.Key
	dev := m.Dev
	a.mu.Unlock()

	var zeilen []wire.Job
	cursor := ""
	for {
		seite, err := a.host.JobHistory(ctx, id, von, cursor)
		if err != nil {
			a.logf.Printf("verlauf %s: %v", id, err)
			return
		}
		zeilen = append(zeilen, seite.Items...)
		if seite.Cursor == "" || len(seite.Items) == 0 || len(zeilen) >= 5000 {
			break
		}
		cursor = seite.Cursor
	}
	slices.SortFunc(zeilen, func(x, y wire.Job) int {
		return cmp.Compare(unixZeiger(x.Ended), unixZeiger(y.Ended))
	})

	var jobs []spooly.Auftrag
	var ids []string
	var notizen []Notiz
	var bis int64
	for _, z := range zeilen {
		if slices.Contains(bekannt, z.ID) {
			continue
		}
		auftrag, ok := auftragAusHistorie(z)
		if !ok {
			continue
		}
		jobs = append(jobs, auftrag)
		ids = append(ids, z.ID)
		notizen = append(notizen, Notiz{ID: z.ID, Datei: auftrag.Filename, Ende: auftrag.EndTime})
		bis = max(bis, auftrag.EndTime)
	}

	plaetze := verbrauch.Plaetze(dev.State)
	for len(jobs) > 0 {
		n := min(stapel, len(jobs))
		stand := baueStand(dev, plaetze)
		stand.Jobs = jobs[:n]
		body, err := json.Marshal(stand)
		if err != nil {
			a.logf.Printf("verlauf %s: %v", id, err)
			return
		}
		if err := a.puffer.Anhaengen(key, body); err != nil {
			a.logf.Printf("puffer: %v", err)
		}
		jobs = jobs[n:]
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	for _, jid := range ids {
		g.Bekannt = merken(g.Bekannt, jid)
	}
	for _, n := range notizen {
		g.Notizen = merkeNotiz(g.Notizen, n)
	}
	if g.Lauf != nil && slices.Contains(ids, g.Lauf.JobID) {
		g.Lauf = nil
	}
	g.HistorieBis = max(g.HistorieBis, bis)
	g.HistorieOK = true
	a.speichernLog()
}

// unixZeiger sortiert nach Ende. Ohne Ende kommt der Druck nach vorn.
func unixZeiger(t *time.Time) int64 {
	if t == nil {
		return 0
	}
	return t.Unix()
}
