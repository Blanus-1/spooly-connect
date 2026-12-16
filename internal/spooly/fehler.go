package spooly

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// ErrNeuVerbinden heißt: Die Kopplung ist weg (Token abgelehnt oder nie
// vorhanden). Der Nutzer muss neu koppeln.
var ErrNeuVerbinden = errors.New("spooly: Kopplung verloren, bitte neu verbinden")

// Ausgang der Kopplung, wenn der Nutzer nicht mehr mitspielt.
var (
	ErrAbgelehnt  = errors.New("spooly: Kopplung in Spooly abgelehnt")
	ErrAbgelaufen = errors.New("spooly: Code abgelaufen")
)

// OAuthFehler ist eine Fehlerantwort der OAuth-Endpunkte.
type OAuthFehler struct {
	Status int
	Code   string
	Text   string
}

func (e *OAuthFehler) Error() string {
	return fmt.Sprintf("spooly: oauth %d %s %s", e.Status, e.Code, e.Text)
}

// APIFehler ist eine Fehlerantwort der API (Vertrag Abschnitt 5).
type APIFehler struct {
	Status  int
	Code    string
	Message string
	// Limit und Aktuell nennt Spooly bei FILAMENT_LIMIT_REACHED.
	Limit   int
	Aktuell int
}

func (e *APIFehler) Error() string {
	return fmt.Sprintf("spooly: http %d %s %s", e.Status, e.Code, e.Message)
}

// leseFehler zerlegt den Körper einer Fehlerantwort. Die API antwortet mit
// {"detail":{"code","message"}}, die OAuth-Token-Route mit {"error":"code"}.
// Zur Sicherheit gelten auch {"error":{"code","message"}} und {"detail":"text"}.
func leseFehler(body []byte) (code, text string) {
	var huelle struct {
		Error  json.RawMessage `json:"error"`
		Detail json.RawMessage `json:"detail"`
		Desc   string          `json:"error_description"`
	}
	if json.Unmarshal(body, &huelle) != nil {
		return "", strings.TrimSpace(string(body[:min(len(body), 200)]))
	}
	var objekt struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(huelle.Detail, &objekt) == nil && objekt.Code != "" {
		return objekt.Code, objekt.Message
	}
	if json.Unmarshal(huelle.Error, &objekt) == nil && objekt.Code != "" {
		return objekt.Code, objekt.Message
	}
	var kurz string
	if json.Unmarshal(huelle.Error, &kurz) == nil {
		code = kurz
	}
	text = huelle.Desc
	if text == "" {
		_ = json.Unmarshal(huelle.Detail, &text)
	}
	return code, text
}

func apiFehler(status int, body []byte) *APIFehler {
	code, text := leseFehler(body)
	limit, aktuell := leseGrenzen(body)
	return &APIFehler{Status: status, Code: code, Message: text, Limit: limit, Aktuell: aktuell}
}

// leseGrenzen holt die Zahlen des Gratis-Limits aus detail, direkt oder unter
// detail.data (Vertrag Abschnitt 4).
func leseGrenzen(body []byte) (limit, aktuell int) {
	type zahlen struct {
		Limit   int `json:"limit"`
		Current int `json:"current"`
	}
	var h struct {
		Detail struct {
			zahlen
			Data zahlen `json:"data"`
		} `json:"detail"`
	}
	if json.Unmarshal(body, &h) != nil {
		return 0, 0
	}
	if h.Detail.Limit > 0 {
		return h.Detail.Limit, h.Detail.Current
	}
	return h.Detail.Data.Limit, h.Detail.Data.Current
}

// Klasse sagt, wie der Aufrufer auf einen Fehler reagieren soll (Vertrag
// Abschnitt 5).
type Klasse int

const (
	// KlasseOK: kein Fehler.
	KlasseOK Klasse = iota
	// KlasseWiederholen: 429, 5xx, Netzfehler, nicht freigeschaltet. Später
	// noch einmal.
	KlasseWiederholen
	// KlasseVerwerfen: 413 und 422. Die Meldung wird nie angenommen.
	KlasseVerwerfen
	// KlasseNeuAnmelden: 404, der Drucker ist in Spooly nicht bekannt.
	KlasseNeuAnmelden
	// KlasseCloudAktiv: 409, der Drucker hängt noch an der Prusa-Cloud. Der
	// Hinweis gehört zum Drucker, die Meldung wird später noch einmal versucht.
	KlasseCloudAktiv
	// KlasseNeuVerbinden: 401 nach dem Erneuern oder Token weg.
	KlasseNeuVerbinden
)

// Klassifizieren ordnet einen Fehler der Client-Methoden ein.
func Klassifizieren(err error) Klasse {
	if err == nil {
		return KlasseOK
	}
	if errors.Is(err, ErrNeuVerbinden) {
		return KlasseNeuVerbinden
	}
	var api *APIFehler
	if !errors.As(err, &api) {
		return KlasseWiederholen
	}
	switch {
	case api.Status == http.StatusUnauthorized:
		return KlasseNeuVerbinden
	case api.Status == http.StatusRequestEntityTooLarge || api.Status == http.StatusUnprocessableEntity:
		return KlasseVerwerfen
	case api.Status == http.StatusNotFound:
		return KlasseNeuAnmelden
	case api.Status == http.StatusConflict && api.Code == "cloud_active":
		return KlasseCloudAktiv
	}
	return KlasseWiederholen
}

// NichtFreigeschaltet erkennt 403 feature_disabled: Der Schalter für das Konto
// ist aus.
func NichtFreigeschaltet(err error) bool {
	var api *APIFehler
	return errors.As(err, &api) && api.Status == http.StatusForbidden && api.Code == "feature_disabled"
}
