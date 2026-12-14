package spooly

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"
)

// CodeHolen fragt einen Gerätecode an (1a). Der Nutzer bestätigt ihn in Spooly.
func (c *Client) CodeHolen(ctx context.Context) (Geraetecode, error) {
	var code Geraetecode
	felder := url.Values{"client_id": {ClientID}, "scope": {Scope}}
	status, body, err := c.formular(ctx, "/api/oauth/device_authorization", felder)
	if err != nil {
		return code, err
	}
	if status != http.StatusOK {
		return code, oauthFehler(status, body)
	}
	if err := json.Unmarshal(body, &code); err != nil || code.DeviceCode == "" || code.UserCode == "" {
		return code, errors.New("spooly: Antwort ohne Code")
	}
	return code, nil
}

// Warten fragt nach der Bestätigung (1b), bis sie da ist. Beim Erfolg liegen
// die Token im Datenordner. Sonst kommen ErrAbgelehnt, ErrAbgelaufen, der
// Fehler des Kontexts oder ein unerwarteter Fehler der Gegenseite zurück.
func (c *Client) Warten(ctx context.Context, code Geraetecode) error {
	intervall := time.Duration(code.Interval) * time.Second
	if intervall <= 0 {
		intervall = 5 * time.Second
	}
	gueltig := time.Duration(code.ExpiresIn) * time.Second
	if gueltig <= 0 {
		gueltig = 10 * time.Minute
	}
	ablauf := c.jetzt().Add(gueltig)

	felder := url.Values{
		"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		"device_code": {code.DeviceCode},
		"client_id":   {ClientID},
	}
	for {
		if err := c.schlafen(ctx, intervall); err != nil {
			return err
		}
		if c.jetzt().After(ablauf) {
			return ErrAbgelaufen
		}

		status, body, err := c.formular(ctx, "/api/oauth/token", felder)
		if err != nil {
			if cerr := ctx.Err(); cerr != nil {
				return cerr
			}
			// Netz weg: weiter versuchen, bis der Code abläuft.
			continue
		}
		if status == http.StatusOK {
			var a tokenAntwort
			if err := json.Unmarshal(body, &a); err != nil || a.AccessToken == "" {
				return errors.New("spooly: Token-Antwort unbrauchbar")
			}
			// Mit Abmelden und Erneuern abgestimmt: nach einem Trennen kommt
			// kein Token mehr in die Datei.
			c.rmu.Lock()
			defer c.rmu.Unlock()
			if err := ctx.Err(); err != nil {
				return err
			}
			return c.speichern(a)
		}

		fehler := oauthFehler(status, body)
		switch fehler.Code {
		case "authorization_pending":
		case "slow_down":
			intervall += 5 * time.Second
		case "access_denied":
			return ErrAbgelehnt
		case "expired_token":
			return ErrAbgelaufen
		default:
			if status < 500 && status != http.StatusTooManyRequests {
				return fehler
			}
		}
	}
}
