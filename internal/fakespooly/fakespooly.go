// Package fakespooly spielt die Seite von Spooly nach, die die Erweiterung
// braucht (Vertrag Abschnitt 1, 2, 4 und 6). Nur für den Ende-zu-Ende-Test:
// Es gibt ein Konto, zwei Spulen und keine Prüfung über das Nötige hinaus.
// Alle Anfragen, die etwas ändern, landen als JSON-Zeile im Protokoll.
package fakespooly

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Server hält den Zustand des Testkontos.
type Server struct {
	protokoll io.Writer

	mu         sync.Mutex
	abfragen   map[string]int
	eingeloest map[string]bool
	zugriff    map[string]bool
	erneuern   map[string]bool
	drucker    map[string]*drucker
	zuordnung  map[string]string
	geleert    map[string]bool
	drucke     []*druck
	spulen     []spule
	abo        kontoZustand
	aufgaben   []*aufgabe
	aenderung  map[int]*wartungsAenderung
	zaehler    int
}

// drucker ist ein angemeldeter Drucker, Koepfe der zuletzt gemeldete Stand.
type drucker struct {
	Key, ID, Name, Model, Serial string

	Koepfe []kopf
}

type kopf struct {
	Exist  bool   `json:"exist"`
	TagUID string `json:"tag_uid"`
}

// druck ist ein gemeldeter Auftrag mit den Grammanteilen je Platz.
type druck struct {
	Key, JobID, ID, Datei, Status string

	Beginn, Ende int64
	Gramm        float64
	Gemessen     bool
	Anteile      []anteil
}

type anteil struct {
	Platz int
	Gramm float64
}

type spule struct {
	ID           string   `json:"id"`
	Number       int      `json:"number"`
	Title        string   `json:"title"`
	Hersteller   string   `json:"manufacturer"`
	Material     string   `json:"material"`
	Finish       *string  `json:"finish"`
	Farbe        string   `json:"color_hex"`
	Farbname     string   `json:"color_name"`
	Rest         float64  `json:"remaining_grams"`
	Groesse      float64  `json:"spool_size_grams"`
	Ort          string   `json:"location"`
	FillLevel    *string  `json:"fill_level"`
	LabelPrinted bool     `json:"label_printed"`
	Preis        *float64 `json:"price"`
}

// New legt einen leeren Server an. Ins Protokoll kommt je Anfrage mit
// Schreibzugriff eine JSON-Zeile (zeit, methode, pfad, status, body).
func New(protokoll io.Writer) *Server {
	if protokoll == nil {
		protokoll = io.Discard
	}
	return &Server{
		protokoll:  protokoll,
		abfragen:   map[string]int{},
		eingeloest: map[string]bool{},
		zugriff:    map[string]bool{},
		erneuern:   map[string]bool{},
		drucker:    map[string]*drucker{},
		zuordnung:  map[string]string{},
		geleert:    map[string]bool{},
		spulen:     startSpulen(),
		abo:        kontoZustand{Plan: "pro", Limit: 20},
		aenderung:  map[int]*wartungsAenderung{},
	}
}

var schluesselForm = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Handler liefert die Routen.
func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /api/oauth/device_authorization", s.codeHolen)
	m.HandleFunc("POST /api/oauth/token", s.token)

	const lan = "/api/v1/lan/prusa-connect"
	m.HandleFunc("POST "+lan+"/printers", s.auth(s.anmelden))
	m.HandleFunc("POST "+lan+"/printers/{key}/state", s.auth(s.stand))
	m.HandleFunc("DELETE "+lan+"/printers/{key}", s.auth(s.entfernen))
	m.HandleFunc("GET "+lan+"/printers/{key}/slots", s.auth(s.plaetze))
	m.HandleFunc("GET "+lan+"/printers/{key}/prints", s.auth(s.auftraege))
	m.HandleFunc("GET "+lan+"/konto", s.auth(s.konto))
	m.HandleFunc("GET /api/v1/spools", s.auth(s.spulenListe))
	m.HandleFunc("GET /api/v1/prints", s.auth(s.druckListe))
	m.HandleFunc("PUT /api/v1/slots/{id}", s.auth(s.slotSetzen))
	m.HandleFunc("DELETE /api/v1/slots/{id}", s.auth(s.slotLeeren))
	m.HandleFunc("POST /api/v1/import/prusa-materials", s.auth(s.uebernahme))
	m.HandleFunc("POST /api/v1/spools", s.auth(s.spuleAnlegen))
	m.HandleFunc("GET /api/v1/statistics", s.auth(s.statistik))
	m.HandleFunc("GET /api/v1/maintenance", s.auth(s.wartung))
	m.HandleFunc("POST /api/v1/maintenance/tasks/{id}/complete", s.auth(s.erledigt))
	m.HandleFunc("POST "+lan+"/changes/{id}/undo", s.auth(s.rueckgaengig))
	m.HandleFunc("POST /fake/konto", s.kontoSetzen)
	return s.protokollieren(m)
}

type mitStatus struct {
	http.ResponseWriter
	status int
}

func (w *mitStatus) WriteHeader(c int) {
	w.status = c
	w.ResponseWriter.WriteHeader(c)
}

func (s *Server) protokollieren(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		roh, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		r.Body = io.NopCloser(bytes.NewReader(roh))
		mw := &mitStatus{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(mw, r)
		if r.Method == http.MethodGet || strings.HasPrefix(r.URL.Path, "/fake/") {
			return
		}
		zeile := map[string]any{"zeit": time.Now().UTC().Format(time.RFC3339Nano), "methode": r.Method, "pfad": r.URL.Path, "status": mw.status}
		switch {
		case json.Valid(roh) && len(roh) > 0:
			zeile["body"] = json.RawMessage(roh)
		case len(roh) > 0:
			// Formulare (OAuth) ohne die Geheimnisse
			zeile["body"] = "formular"
		}
		out, _ := json.Marshal(zeile)
		s.mu.Lock()
		_, _ = s.protokoll.Write(append(out, '\n'))
		s.mu.Unlock()
	})
}

func zufall(vorsatz string) string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return vorsatz + hex.EncodeToString(b)
}

func schreibe(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fehler(w http.ResponseWriter, status int, code, text string) {
	schreibe(w, status, map[string]any{"detail": map[string]string{"code": code, "message": text}})
}

func oauthFehler(w http.ResponseWriter, code string) {
	schreibe(w, http.StatusBadRequest, map[string]string{"error": code})
}

func (s *Server) auth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		s.mu.Lock()
		ok := s.zugriff[t]
		s.mu.Unlock()
		if !ok {
			fehler(w, http.StatusUnauthorized, "unauthorized", "Token ungültig")
			return
		}
		h(w, r)
	}
}

// 1a: Der Code ist sofort bestätigbar, Abfragen kommen im Sekundentakt.
func (s *Server) codeHolen(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("client_id") != "spooly-prusa-connect" {
		oauthFehler(w, "invalid_client")
		return
	}
	dc := zufall("dc_")
	s.mu.Lock()
	s.abfragen[dc] = 0
	s.mu.Unlock()
	url := "https://spooly.test/koppeln"
	schreibe(w, http.StatusOK, map[string]any{"device_code": dc, "user_code": "TEST-CODE", "verification_uri": url, "verification_uri_complete": url + "?code=TEST-CODE", "expires_in": 600, "interval": 1})
}

// 1b und 1c: Beim zweiten Abfragen gilt der Code als bestätigt.
func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch r.FormValue("grant_type") {
	case "urn:ietf:params:oauth:grant-type:device_code":
		dc := r.FormValue("device_code")
		n, bekannt := s.abfragen[dc]
		if !bekannt || s.eingeloest[dc] {
			oauthFehler(w, "expired_token")
			return
		}
		s.abfragen[dc] = n + 1
		if n+1 < 2 {
			oauthFehler(w, "authorization_pending")
			return
		}
		s.eingeloest[dc] = true
	case "refresh_token":
		rt := r.FormValue("refresh_token")
		if !s.erneuern[rt] {
			oauthFehler(w, "invalid_grant")
			return
		}
		delete(s.erneuern, rt)
	default:
		oauthFehler(w, "unsupported_grant_type")
		return
	}
	at, rt := zufall("spk_"), zufall("rt_")
	s.zugriff[at], s.erneuern[rt] = true, true
	schreibe(w, http.StatusOK, map[string]any{"access_token": at, "refresh_token": rt, "token_type": "Bearer", "expires_in": 3600, "scope": "spooly.read spooly.write"})
}

// 2a
func (s *Server) anmelden(w http.ResponseWriter, r *http.Request) {
	var in struct{ Key, Name, Model, Serial string }
	if json.NewDecoder(r.Body).Decode(&in) != nil || !schluesselForm.MatchString(in.Key) || in.Model == "" || in.Serial == "" {
		fehler(w, http.StatusUnprocessableEntity, "invalid", "Anmeldung unvollständig")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	status := "bekannt"
	d := s.drucker[in.Key]
	if d == nil {
		status = "neu"
		d = &drucker{Key: in.Key, ID: "lan_" + in.Key[:10]}
		s.drucker[in.Key] = d
		s.wartungAnlegen(d, in.Model)
	}
	d.Name, d.Model, d.Serial = in.Name, in.Model, in.Serial
	schreibe(w, http.StatusOK, map[string]string{"printer_id": d.ID, "status": status})
}

type standIn struct {
	HeadsState []kopf    `json:"heads_state"`
	Jobs       []jobMeld `json:"jobs"`
}

type jobMeld struct {
	JobID     string    `json:"job_id"`
	Filename  string    `json:"filename"`
	Status    string    `json:"status"`
	StartTime int64     `json:"start_time"`
	EndTime   int64     `json:"end_time"`
	Metadata  metaMeld  `json:"metadata"`
	Gemessen  []gemMeld `json:"gemessen"`
}

type metaMeld struct {
	Gewicht float64 `json:"filament_weight_total_g"`
}

type gemMeld struct {
	Platz  int     `json:"platz"`
	Gramm  float64 `json:"gramm"`
	Quelle string  `json:"quelle"`
}

func slotID(d *drucker, platz int) string { return "slot_" + d.Key[:8] + "_" + strconv.Itoa(platz) }

// 2b: Neue Aufträge merken wir uns je job_id, die ersten beiden Plätze mit
// Filament bekommen die Beispielspulen, wie es der Slot-Autopilot täte.
func (s *Server) stand(w http.ResponseWriter, r *http.Request) {
	var in standIn
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		fehler(w, http.StatusUnprocessableEntity, "invalid", "Stand unlesbar")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.drucker[r.PathValue("key")]
	if d == nil {
		fehler(w, http.StatusNotFound, "not_found", "Drucker unbekannt")
		return
	}
	d.Koepfe = in.HeadsState
	for i, k := range d.Koepfe {
		id := slotID(d, i+1)
		if i < 2 && k.Exist && s.zuordnung[id] == "" && !s.geleert[id] {
			s.zuordnung[id] = s.spulen[i].ID
		}
	}

	neu := 0
	for _, j := range in.Jobs {
		if s.druckVon(d.Key, j.JobID) != nil {
			continue
		}
		neu++
		p := &druck{Key: d.Key, JobID: j.JobID, ID: "pr_" + strconv.Itoa(len(s.drucke)+1), Datei: j.Filename, Beginn: j.StartTime, Ende: j.EndTime}
		switch j.Status {
		case "completed":
			p.Status = "success"
		case "cancelled":
			p.Status = "cancelled"
		case "error":
			p.Status = "failed"
		default:
			p.Status = "unknown"
		}
		for _, g := range j.Gemessen {
			p.Gramm += g.Gramm
			p.Anteile = append(p.Anteile, anteil{g.Platz, g.Gramm})
			if g.Quelle == "odometer" || g.Quelle == "tag" {
				p.Gemessen = true
			}
		}
		if len(j.Gemessen) == 0 {
			p.Gramm = j.Metadata.Gewicht
		}
		s.drucke = append(s.drucke, p)
	}
	schreibe(w, http.StatusOK, map[string]any{"ok": true, "new": neu, "total": len(in.Jobs)})
}

func (s *Server) druckVon(key, job string) *druck {
	for _, p := range s.drucke {
		if p.Key == key && p.JobID == job {
			return p
		}
	}
	return nil
}

// 2c
func (s *Server) entfernen(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drucker[r.PathValue("key")] == nil {
		fehler(w, http.StatusNotFound, "not_found", "Drucker unbekannt")
		return
	}
	delete(s.drucker, r.PathValue("key"))
	schreibe(w, http.StatusOK, map[string]bool{"ok": true})
}

// spuleVon sucht eine Spule. Wer sie aufruft, hält die Sperre.
func (s *Server) spuleVon(id string) *spule {
	for i := range s.spulen {
		if s.spulen[i].ID == id {
			return &s.spulen[i]
		}
	}
	return nil
}

// 6a
func (s *Server) plaetze(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.drucker[r.PathValue("key")]
	if d == nil {
		fehler(w, http.StatusNotFound, "not_found", "Drucker unbekannt")
		return
	}
	liste := []map[string]any{}
	for i, k := range d.Koepfe {
		id := slotID(d, i+1)
		z := map[string]any{"platz": i + 1, "slot_id": id, "zustand": "leer", "spool": nil, "quelle": nil}
		if sp := s.spuleVon(s.zuordnung[id]); sp != nil {
			z["zustand"] = "zugeordnet"
			z["quelle"] = "zugeordnet"
			if k.TagUID != "" {
				z["quelle"] = "nfc"
			}
			z["spool"] = map[string]any{"id": sp.ID, "number": sp.Number, "title": sp.Title, "material": sp.Material, "color_hex": sp.Farbe, "remaining_grams": sp.Rest, "fill_level": sp.stufe()}
		} else if k.Exist {
			z["zustand"] = "unbekannt"
		}
		liste = append(liste, z)
	}
	schreibe(w, http.StatusOK, map[string]any{"printer_id": d.ID, "autopilot": true, "slots": liste})
}

func (s *Server) anteile(d *drucker, p *druck) []map[string]any {
	out := []map[string]any{}
	for _, a := range p.Anteile {
		e := map[string]any{"id": nil, "number": nil, "title": "Nicht zugeordnet", "grams": a.Gramm, "cost": nil}
		if sp := s.spuleVon(s.zuordnung[slotID(d, a.Platz)]); sp != nil {
			e["id"], e["number"], e["title"] = sp.ID, sp.Number, sp.Title
			if k := s.kosten(sp, a.Gramm); k != nil {
				e["cost"] = *k
			}
		}
		out = append(out, e)
	}
	return out
}

// 6b
func (s *Server) auftraege(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.drucker[r.PathValue("key")]
	if d == nil {
		fehler(w, http.StatusNotFound, "not_found", "Drucker unbekannt")
		return
	}
	liste := []map[string]any{}
	for _, id := range strings.Split(r.URL.Query().Get("ids"), ",") {
		if p := s.druckVon(d.Key, id); p != nil {
			liste = append(liste, map[string]any{"job_id": p.JobID, "print_id": p.ID, "status": p.Status, "grams": p.Gramm, "gemessen": p.Gemessen, "offen": false, "spools": s.anteile(d, p), "cost": s.druckKosten(d, p), "currency": waehrung})
		}
	}
	schreibe(w, http.StatusOK, map[string]any{"prints": liste})
}

// 6c
func (s *Server) konto(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	plan := s.abo.Plan
	s.mu.Unlock()
	schreibe(w, http.StatusOK, map[string]string{"email_hint": "te•••••@example.com", "plan": plan})
}

func (s *Server) spulenListe(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	liste := make([]spule, len(s.spulen))
	for i, sp := range s.spulen {
		sp.FillLevel = sp.stufe()
		liste[i] = sp
	}
	s.mu.Unlock()
	schreibe(w, http.StatusOK, map[string]any{"items": liste, "total": len(liste)})
}

func (s *Server) druckListe(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	liste := append([]*druck(nil), s.drucke...)
	sort.Slice(liste, func(i, j int) bool { return liste[i].Ende > liste[j].Ende })
	items := []map[string]any{}
	for _, p := range liste {
		d := s.drucker[p.Key]
		if d == nil {
			continue
		}
		von, bis := time.Unix(p.Beginn, 0).UTC().Format(time.RFC3339), time.Unix(p.Ende, 0).UTC().Format(time.RFC3339)
		items = append(items, map[string]any{"id": p.ID, "name": p.Datei, "status": p.Status, "printer": d.Name, "started_at": von, "finished_at": bis, "spools": s.anteile(d, p)})
	}
	schreibe(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) slotSetzen(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SpoolID string `json:"spool_id"`
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if json.NewDecoder(r.Body).Decode(&in) != nil || s.spuleVon(in.SpoolID) == nil {
		fehler(w, http.StatusNotFound, "not_found", "Spule unbekannt")
		return
	}
	s.zuordnung[r.PathValue("id")] = in.SpoolID
	delete(s.geleert, r.PathValue("id"))
	schreibe(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) slotLeeren(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	delete(s.zuordnung, r.PathValue("id"))
	s.geleert[r.PathValue("id")] = true
	s.mu.Unlock()
	schreibe(w, http.StatusOK, map[string]bool{"ok": true})
}

// 4: Alles ist neu, das Konto ist Pro und hat kein Limit.
type materials struct {
	MaterialsID string `json:"materials_id"`
}

func (s *Server) uebernahme(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DryRun bool        `json:"dry_run"`
		Spools []materials `json:"spools"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.Spools) > 500 {
		fehler(w, http.StatusUnprocessableEntity, "invalid", "Übernahme unlesbar")
		return
	}
	zeilen := []map[string]any{}
	for i, sp := range in.Spools {
		var id any
		if !in.DryRun {
			id = "sp_neu_" + strconv.Itoa(i+1)
		}
		zeilen = append(zeilen, map[string]any{"materials_id": sp.MaterialsID, "status": "neu", "spool_id": id})
	}
	antwort := map[string]any{"gefunden": len(zeilen), "neu": len(zeilen), "schon_da": 0, "passen": len(zeilen), "limit": nil, "pro": true, "angelegt": 0, "zugeordnet": 0, "spulen": zeilen}
	if !in.DryRun {
		antwort["angelegt"] = len(zeilen)
	}
	schreibe(w, http.StatusOK, antwort)
}
