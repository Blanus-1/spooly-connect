// Package spooly ist der Client für die Schnittstelle der Erweiterung auf
// spooly.eu: Kopplung per Gerätecode, Drucker anmelden, Stand melden.
package spooly

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Blanus-1/spooly-connect/internal/datei"
)

const (
	ClientID = "spooly-prusa-connect"
	Scope    = "spooly.read spooly.write"
)

// Client spricht mit spooly.eu. Token und Refresh-Token liegen als Datei im
// Datenordner und tauchen nie im Log auf.
type Client struct {
	base  string
	hc    *http.Client
	agent string
	pfad  string

	mu     sync.Mutex
	tokens Tokens
	rmu    sync.Mutex

	jetzt    func() time.Time
	schlafen func(ctx context.Context, d time.Duration) error
}

// NewClient liest vorhandene Token aus dem Datenordner. base ist die Adresse
// ohne Pfad, etwa https://spooly.eu.
func NewClient(base, datenordner, version string) *Client {
	c := &Client{base: strings.TrimRight(base, "/"), agent: "spooly-connect/" + version}
	c.hc = &http.Client{Timeout: 30 * time.Second}
	c.pfad = filepath.Join(datenordner, "spooly-token.json")
	c.jetzt = time.Now
	c.schlafen = pause
	if err := datei.Lesen(c.pfad, &c.tokens); err != nil {
		c.tokens = Tokens{}
	}
	return c
}

func pause(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Gekoppelt sagt, ob ein Token vorliegt. Ob es noch gilt, zeigt sich erst beim
// nächsten Aufruf.
func (c *Client) Gekoppelt() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tokens.Access != ""
}

// Abmelden vergisst die Token. Ein Erneuern, das gerade läuft, wird vorher
// abgewartet, damit es die Token nicht wieder hinschreibt.
func (c *Client) Abmelden() error {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	return c.vergessen()
}

func (c *Client) vergessen() error {
	c.mu.Lock()
	c.tokens = Tokens{}
	c.mu.Unlock()
	if err := os.Remove(c.pfad); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// DruckerAnmelden meldet einen Drucker an (2a). Danach gilt derselbe Schlüssel
// für Stand und Entfernen.
func (c *Client) DruckerAnmelden(ctx context.Context, d Drucker) (AnmeldeAntwort, error) {
	var a AnmeldeAntwort
	err := c.do(ctx, http.MethodPost, "/api/v1/lan/prusa-connect/printers", d, &a)
	return a, err
}

// StandMelden schickt den Stand eines Druckers (2b). stand ist ein Stand oder
// schon fertig kodiertes JSON, etwa aus dem Puffer.
func (c *Client) StandMelden(ctx context.Context, key string, stand any) (StandAntwort, error) {
	var a StandAntwort
	err := c.do(ctx, http.MethodPost, "/api/v1/lan/prusa-connect/printers/"+url.PathEscape(key)+"/state", stand, &a)
	return a, err
}

// DruckerEntfernen löst einen Drucker (2c).
func (c *Client) DruckerEntfernen(ctx context.Context, key string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/lan/prusa-connect/printers/"+url.PathEscape(key), nil, nil)
}

// do schickt eine Anfrage mit Bearer-Token. Bei 401 wird einmal erneuert und
// wiederholt.
func (c *Client) do(ctx context.Context, methode, pfad string, body, out any) error {
	var roh []byte
	if body != nil {
		var err error
		if roh, err = json.Marshal(body); err != nil {
			return err
		}
	}
	for versuch := 0; ; versuch++ {
		token, err := c.zugriff(ctx)
		if err != nil {
			return err
		}
		status, antwort, err := c.anfrage(ctx, methode, pfad, token, roh)
		if err != nil {
			return err
		}
		if status == http.StatusUnauthorized && versuch == 0 {
			if err := c.erneuern(ctx, token); err != nil {
				return err
			}
			continue
		}
		if status < 200 || status > 299 {
			return apiFehler(status, antwort)
		}
		if out != nil && len(antwort) > 0 {
			return json.Unmarshal(antwort, out)
		}
		return nil
	}
}

func (c *Client) anfrage(ctx context.Context, methode, pfad, token string, body []byte) (int, []byte, error) {
	var leser io.Reader
	if body != nil {
		leser = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, methode, c.base+pfad, leser)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.senden(req)
}

func (c *Client) formular(ctx context.Context, pfad string, felder url.Values) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+pfad, strings.NewReader(felder.Encode()))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.senden(req)
}

func (c *Client) senden(req *http.Request) (int, []byte, error) {
	req.Header.Set("User-Agent", c.agent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, body, err
}

// zugriff liefert ein gültiges Zugriffstoken und erneuert es vorher, wenn es
// bald abläuft.
func (c *Client) zugriff(ctx context.Context) (string, error) {
	c.mu.Lock()
	t := c.tokens
	c.mu.Unlock()
	if t.Access == "" {
		return "", ErrNeuVerbinden
	}
	if t.Refresh != "" && t.Ablauf != 0 && c.jetzt().Unix() > t.Ablauf-60 {
		if err := c.erneuern(ctx, t.Access); err != nil {
			return "", err
		}
		c.mu.Lock()
		t = c.tokens
		c.mu.Unlock()
	}
	return t.Access, nil
}

// erneuern holt ein neues Tokenpaar (1c). alt ist das Token, das nicht mehr
// ging: Hat inzwischen jemand anderes erneuert, passiert nichts.
func (c *Client) erneuern(ctx context.Context, alt string) error {
	c.rmu.Lock()
	defer c.rmu.Unlock()

	c.mu.Lock()
	t := c.tokens
	c.mu.Unlock()
	if t.Access != alt {
		return nil
	}
	if t.Refresh == "" {
		return ErrNeuVerbinden
	}

	felder := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.Refresh}, "client_id": {ClientID}}
	status, body, err := c.formular(ctx, "/api/oauth/token", felder)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		fehler := oauthFehler(status, body)
		if status == http.StatusBadRequest && fehler.Code == "invalid_grant" {
			_ = c.vergessen()
			return ErrNeuVerbinden
		}
		return fehler
	}
	var neu tokenAntwort
	if err := json.Unmarshal(body, &neu); err != nil || neu.AccessToken == "" {
		return errors.New("spooly: Antwort beim Erneuern unbrauchbar")
	}
	return c.speichern(neu)
}

func (c *Client) speichern(a tokenAntwort) error {
	t := Tokens{Access: a.AccessToken, Refresh: a.RefreshToken}
	if a.ExpiresIn > 0 {
		t.Ablauf = c.jetzt().Unix() + a.ExpiresIn
	}
	c.mu.Lock()
	c.tokens = t
	c.mu.Unlock()
	return datei.Schreiben(c.pfad, t)
}

func oauthFehler(status int, body []byte) *OAuthFehler {
	code, text := leseFehler(body)
	return &OAuthFehler{Status: status, Code: code, Text: text}
}
