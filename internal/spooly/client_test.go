package spooly

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// testServer antwortet je Pfad mit einer Liste von Antworten, der Reihe nach.
// Die letzte gilt für alle weiteren Aufrufe.
type testServer struct {
	mu       sync.Mutex
	antwort  map[string][]testAntwort
	aufrufe  map[string]int
	formular map[string][]map[string]string
	kopfAuth map[string][]string
	kopfUA   string
}

type testAntwort struct {
	status int
	body   string
}

func neuerTestServer(t *testing.T) (*testServer, *Client) {
	t.Helper()
	ts := &testServer{
		antwort:  map[string][]testAntwort{},
		aufrufe:  map[string]int{},
		formular: map[string][]map[string]string{},
		kopfAuth: map[string][]string{},
	}
	srv := httptest.NewServer(http.HandlerFunc(ts.dienen))
	t.Cleanup(srv.Close)

	c := NewClient(srv.URL, t.TempDir(), "9.9.9")
	c.schlafen = func(context.Context, time.Duration) error { return nil }
	return ts, c
}

func (ts *testServer) dienen(w http.ResponseWriter, r *http.Request) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.kopfUA = r.Header.Get("User-Agent")
	ts.kopfAuth[r.URL.Path] = append(ts.kopfAuth[r.URL.Path], r.Header.Get("Authorization"))

	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		_ = r.ParseForm()
		felder := map[string]string{}
		for k := range r.PostForm {
			felder[k] = r.PostForm.Get(k)
		}
		ts.formular[r.URL.Path] = append(ts.formular[r.URL.Path], felder)
	}

	liste := ts.antwort[r.URL.Path]
	if len(liste) == 0 {
		http.NotFound(w, r)
		return
	}
	i := min(ts.aufrufe[r.URL.Path], len(liste)-1)
	ts.aufrufe[r.URL.Path]++
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(liste[i].status)
	_, _ = io.WriteString(w, liste[i].body)
}

func (ts *testServer) setze(pfad string, a ...testAntwort) {
	ts.mu.Lock()
	ts.antwort[pfad] = a
	ts.mu.Unlock()
}

const (
	pfadCode  = "/api/oauth/device_authorization"
	pfadToken = "/api/oauth/token"
	pfadDruck = "/api/v1/lan/prusa-connect/printers"
)

const tokenOK = `{"access_token":"spk_neu","refresh_token":"r2","token_type":"Bearer","expires_in":3600}`

func TestKopplungDurchlauf(t *testing.T) {
	ts, c := neuerTestServer(t)
	ts.setze(pfadCode, testAntwort{200, `{"device_code":"dc","user_code":"ABCD-EFGH","verification_uri":"https://spooly.eu/koppeln","verification_uri_complete":"https://spooly.eu/koppeln?code=ABCD-EFGH","expires_in":600,"interval":5}`})
	ts.setze(pfadToken,
		testAntwort{400, `{"error":"authorization_pending"}`},
		testAntwort{400, `{"error":"slow_down"}`},
		testAntwort{200, tokenOK},
	)
	var pausen []time.Duration
	c.schlafen = func(_ context.Context, d time.Duration) error {
		pausen = append(pausen, d)
		return nil
	}

	code, err := c.CodeHolen(context.Background())
	if err != nil || code.UserCode != "ABCD-EFGH" {
		t.Fatalf("code: %+v %v", code, err)
	}
	if got := ts.formular[pfadCode][0]; got["client_id"] != ClientID || got["scope"] != Scope {
		t.Errorf("Formular: %v", got)
	}

	if err := c.Warten(context.Background(), code); err != nil {
		t.Fatal(err)
	}
	want := []time.Duration{5 * time.Second, 5 * time.Second, 10 * time.Second}
	if len(pausen) != 3 || pausen[0] != want[0] || pausen[1] != want[1] || pausen[2] != want[2] {
		t.Errorf("Pausen %v, erwartet %v", pausen, want)
	}
	letzte := ts.formular[pfadToken][2]
	if letzte["grant_type"] != "urn:ietf:params:oauth:grant-type:device_code" || letzte["device_code"] != "dc" || letzte["client_id"] != ClientID {
		t.Errorf("Token-Formular: %v", letzte)
	}
	if ts.kopfUA != "spooly-connect/9.9.9" {
		t.Errorf("User-Agent %q", ts.kopfUA)
	}

	if !c.Gekoppelt() {
		t.Fatal("nicht gekoppelt")
	}
	// Die Datei ist nur für uns lesbar, ein neuer Client findet die Token.
	info, err := os.Stat(c.pfad)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("Token-Datei: %v %v", info, err)
	}
	if neu := NewClient("http://x", filepath.Dir(c.pfad), "1"); !neu.Gekoppelt() {
		t.Error("Token nach Neustart weg")
	}
}

func TestKopplungAbgelehntAbgelaufen(t *testing.T) {
	ts, c := neuerTestServer(t)
	code := Geraetecode{DeviceCode: "dc", ExpiresIn: 600, Interval: 5}

	ts.setze(pfadToken, testAntwort{400, `{"error":"access_denied"}`})
	if err := c.Warten(context.Background(), code); !errors.Is(err, ErrAbgelehnt) {
		t.Errorf("abgelehnt: %v", err)
	}

	ts.setze(pfadToken, testAntwort{400, `{"error":"expired_token"}`})
	if err := c.Warten(context.Background(), code); !errors.Is(err, ErrAbgelaufen) {
		t.Errorf("abgelaufen: %v", err)
	}
	if c.Gekoppelt() {
		t.Error("ohne Bestätigung darf nichts gekoppelt sein")
	}

	// Die Uhr läuft über das Ablaufdatum hinaus, ohne dass der Server etwas sagt.
	ts.setze(pfadToken, testAntwort{400, `{"error":"authorization_pending"}`})
	jetzt := time.Now()
	c.jetzt = func() time.Time { return jetzt }
	c.schlafen = func(_ context.Context, d time.Duration) error {
		jetzt = jetzt.Add(d + 4*time.Minute)
		return nil
	}
	if err := c.Warten(context.Background(), code); !errors.Is(err, ErrAbgelaufen) {
		t.Errorf("Zeit: %v", err)
	}
}

func koppeln(t *testing.T, ts *testServer, c *Client, token string) {
	t.Helper()
	ts.setze(pfadToken, testAntwort{200, token})
	if err := c.Warten(context.Background(), Geraetecode{DeviceCode: "dc"}); err != nil {
		t.Fatal(err)
	}
}

func TestErneuernBei401(t *testing.T) {
	ts, c := neuerTestServer(t)
	koppeln(t, ts, c, `{"access_token":"alt","refresh_token":"r1","expires_in":3600}`)

	ts.setze(pfadToken, testAntwort{200, tokenOK})
	ts.setze(pfadDruck+"/k1/state", testAntwort{401, `{"detail":{"code":"unauthorized"}}`}, testAntwort{200, `{"ok":true,"new":1,"total":1}`})

	a, err := c.StandMelden(context.Background(), "k1", Stand{Firmware: "8.0.2"})
	if err != nil || !a.OK || a.New != 1 {
		t.Fatalf("antwort %+v %v", a, err)
	}
	auth := ts.kopfAuth[pfadDruck+"/k1/state"]
	if len(auth) != 2 || auth[0] != "Bearer alt" || auth[1] != "Bearer spk_neu" {
		t.Errorf("Auth: %v", auth)
	}
	felder := ts.formular[pfadToken]
	if f := felder[len(felder)-1]; f["grant_type"] != "refresh_token" || f["refresh_token"] != "r1" {
		t.Errorf("Refresh-Formular: %v", f)
	}
	var gespeichert Tokens
	if err := json.Unmarshal(mustLesen(t, c.pfad), &gespeichert); err != nil || gespeichert.Access != "spk_neu" || gespeichert.Refresh != "r2" {
		t.Errorf("gespeichert: %+v %v", gespeichert, err)
	}
}

func mustLesen(t *testing.T, pfad string) []byte {
	t.Helper()
	b, err := os.ReadFile(pfad)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestErneuernScheitertEndgueltig(t *testing.T) {
	ts, c := neuerTestServer(t)
	koppeln(t, ts, c, `{"access_token":"alt","refresh_token":"r1","expires_in":3600}`)

	ts.setze(pfadToken, testAntwort{400, `{"error":"invalid_grant"}`})
	ts.setze(pfadDruck+"/k1", testAntwort{401, `{}`})

	err := c.DruckerEntfernen(context.Background(), "k1")
	if !errors.Is(err, ErrNeuVerbinden) || Klassifizieren(err) != KlasseNeuVerbinden {
		t.Fatalf("Fehler: %v", err)
	}
	if c.Gekoppelt() {
		t.Error("Token nach invalid_grant noch da")
	}
	if _, err := os.Stat(c.pfad); !errors.Is(err, os.ErrNotExist) {
		t.Error("Token-Datei nicht gelöscht")
	}
	// Ohne Token geht gar nichts mehr raus.
	if _, err := c.DruckerAnmelden(context.Background(), Drucker{Key: "k"}); !errors.Is(err, ErrNeuVerbinden) {
		t.Errorf("ohne Token: %v", err)
	}
}

func TestTokenLaeuftAb(t *testing.T) {
	ts, c := neuerTestServer(t)
	koppeln(t, ts, c, `{"access_token":"alt","refresh_token":"r1","expires_in":30}`)

	// Ablauf in 30 s ist unter der Reserve von 60 s: vor dem Aufruf erneuern.
	ts.setze(pfadToken, testAntwort{200, tokenOK})
	ts.setze(pfadDruck+"/k1", testAntwort{200, `{"ok":true}`})
	if err := c.DruckerEntfernen(context.Background(), "k1"); err != nil {
		t.Fatal(err)
	}
	if got := ts.kopfAuth[pfadDruck+"/k1"]; len(got) != 1 || got[0] != "Bearer spk_neu" {
		t.Errorf("Auth: %v", got)
	}
}

func TestFehlerKlassen(t *testing.T) {
	ts, c := neuerTestServer(t)
	koppeln(t, ts, c, tokenOK)

	faelle := []struct {
		status int
		body   string
		klasse Klasse
	}{
		{404, `{"detail":{"code":"not_found","message":"unbekannt"}}`, KlasseNeuAnmelden},
		{409, `{"detail":{"code":"cloud_active","message":"Dieser Drucker hängt an der Cloud"}}`, KlasseCloudAktiv},
		{409, `{"detail":{"code":"anderes"}}`, KlasseWiederholen},
		{413, `{}`, KlasseVerwerfen},
		{422, `{"detail":"kaputt"}`, KlasseVerwerfen},
		{429, `{}`, KlasseWiederholen},
		{500, `oops`, KlasseWiederholen},
		{503, `{}`, KlasseWiederholen},
		{403, `{"detail":{"code":"feature_disabled"}}`, KlasseWiederholen},
	}
	for _, f := range faelle {
		ts.setze(pfadDruck+"/k1/state", testAntwort{f.status, f.body})
		_, err := c.StandMelden(context.Background(), "k1", Stand{})
		if got := Klassifizieren(err); got != f.klasse {
			t.Errorf("%d %s: Klasse %d, erwartet %d (%v)", f.status, f.body, got, f.klasse, err)
		}
	}

	ts.setze(pfadDruck+"/k1/state", testAntwort{409, `{"detail":{"code":"cloud_active","message":"Dieser Drucker hängt an der Cloud"}}`})
	_, err := c.StandMelden(context.Background(), "k1", Stand{})
	var api *APIFehler
	if !errors.As(err, &api) || api.Message != "Dieser Drucker hängt an der Cloud" {
		t.Errorf("Text aus error.message: %v", err)
	}

	ts.setze(pfadDruck+"/k1/state", testAntwort{403, `{"detail":{"code":"feature_disabled"}}`})
	_, err = c.StandMelden(context.Background(), "k1", Stand{})
	if !NichtFreigeschaltet(err) {
		t.Errorf("feature_disabled nicht erkannt: %v", err)
	}
}

func TestCodeFehlerImDetailFormat(t *testing.T) {
	ts, c := neuerTestServer(t)
	ts.setze(pfadCode, testAntwort{403, `{"detail":{"code":"feature_disabled","message":"Noch nicht freigeschaltet"}}`})
	_, err := c.CodeHolen(context.Background())
	var of *OAuthFehler
	if !errors.As(err, &of) || of.Status != 403 || of.Code != "feature_disabled" || of.Text != "Noch nicht freigeschaltet" {
		t.Errorf("Fehler: %v", err)
	}
}

func TestKeinTokenNachAbbruch(t *testing.T) {
	ts, c := neuerTestServer(t)
	ts.setze(pfadToken, testAntwort{200, tokenOK})
	ctx, abbruch := context.WithCancel(context.Background())
	c.schlafen = func(context.Context, time.Duration) error {
		abbruch()
		return nil
	}
	if err := c.Warten(ctx, Geraetecode{DeviceCode: "dc"}); err == nil || c.Gekoppelt() {
		t.Errorf("nach Abbruch gekoppelt: %v", err)
	}
}

func TestNetzfehlerWirdWiederholt(t *testing.T) {
	_, c := neuerTestServer(t)
	c.mu.Lock()
	c.tokens = Tokens{Access: "x"}
	c.mu.Unlock()
	c.base = "http://127.0.0.1:1"
	_, err := c.StandMelden(context.Background(), "k1", Stand{})
	if Klassifizieren(err) != KlasseWiederholen {
		t.Errorf("Klasse %d (%v)", Klassifizieren(err), err)
	}
}

func TestAnmeldenSchicktJSON(t *testing.T) {
	ts, c := neuerTestServer(t)
	koppeln(t, ts, c, tokenOK)

	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("Content-Type %q", r.Header.Get("Content-Type"))
		}
		_, _ = io.WriteString(w, `{"printer_id":"p1","status":"uebernommen"}`)
	}))
	defer srv.Close()
	c.base = srv.URL

	a, err := c.DruckerAnmelden(context.Background(), Drucker{Key: "k1", Name: "Core One", Firmware: "8.0.2", Model: "COREONE", Serial: "29876543"})
	if err != nil || a.PrinterID != "p1" || a.Status != "uebernommen" {
		t.Fatalf("antwort %+v %v", a, err)
	}
	want := `{"key":"k1","name":"Core One","hostname":null,"firmware":"8.0.2","model":"COREONE","serial":"29876543"}`
	if body != want {
		t.Errorf("Körper %s", body)
	}
}
