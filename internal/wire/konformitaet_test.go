package wire

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"
)

// Die Vektoren holen wir zur Laufzeit aus dem Prusa-Repo, an einem festen
// Stand (Tag v0.1.0-beta.3). Ohne Netz wird übersprungen.
const vektorURL = "https://raw.githubusercontent.com/prusa3d/prusa-connect/8093c2177599e245d4ff8aac558e201fd8fa5dde/docs/wire/plugin-wire-protocol.json"

type wiederholung struct {
	Byte  int `json:"byte"`
	Count int `json:"count"`
}

type rahmenVektor struct {
	Name          string        `json:"name"`
	Stream        uint32        `json:"stream"`
	Kind          string        `json:"kind"`
	HeaderHex     string        `json:"header_hex"`
	PayloadHex    string        `json:"payload_hex"`
	PayloadRepeat *wiederholung `json:"payload_repeat"`
}

type ablehnungVektor struct {
	Name        string        `json:"name"`
	BytesHex    string        `json:"bytes_hex"`
	BytesRepeat *wiederholung `json:"bytes_repeat"`
	MaxPayload  int           `json:"max_payload_bytes"`
	Reason      string        `json:"reason"`
}

type handshakeVektor struct {
	Name     string     `json:"name"`
	Line     string     `json:"line"`
	Accepted bool       `json:"accepted"`
	Read     *Handshake `json:"read"`
	Reason   string     `json:"reason"`
}

type aushandlungVektor struct {
	Name     string    `json:"name"`
	Host     Handshake `json:"host"`
	Child    Handshake `json:"child"`
	Accepted bool      `json:"accepted"`
	Minor    uint32    `json:"minor"`
	Reason   string    `json:"reason"`
}

type vektoren struct {
	Frames       []rahmenVektor      `json:"frames"`
	Refusals     []ablehnungVektor   `json:"refusals"`
	Handshakes   []handshakeVektor   `json:"handshakes"`
	Negotiations []aushandlungVektor `json:"negotiations"`
}

func ladeVektoren(t *testing.T) vektoren {
	t.Helper()
	client := http.Client{Timeout: 15 * time.Second}
	antwort, err := client.Get(vektorURL)
	if err != nil {
		t.Skipf("Vektoren nicht erreichbar: %v", err)
	}
	defer antwort.Body.Close()
	if antwort.StatusCode != http.StatusOK {
		t.Skipf("Vektoren nicht erreichbar: %s", antwort.Status)
	}
	var v vektoren
	if err := json.NewDecoder(antwort.Body).Decode(&v); err != nil {
		t.Fatalf("Vektoren nicht lesbar: %v", err)
	}
	return v
}

func hexBytes(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func wiederhole(w *wiederholung) []byte {
	if w == nil {
		return nil
	}
	return bytes.Repeat([]byte{byte(w.Byte)}, w.Count)
}

var artNamen = map[string]Kind{
	"control": KindControl,
	"data":    KindData,
	"end":     KindEnd,
	"reset":   KindReset,
	"credit":  KindCredit,
}

func TestVektorenRahmen(t *testing.T) {
	v := ladeVektoren(t)
	if len(v.Frames) == 0 {
		t.Fatal("keine Rahmen-Vektoren")
	}
	for _, rv := range v.Frames {
		t.Run(rv.Name, func(t *testing.T) {
			nutzlast := hexBytes(t, rv.PayloadHex)
			if rv.PayloadRepeat != nil {
				nutzlast = wiederhole(rv.PayloadRepeat)
			}
			f := Frame{Stream: rv.Stream, Kind: artNamen[rv.Kind], Payload: nutzlast}
			erwartet := append(hexBytes(t, rv.HeaderHex), nutzlast...)

			if got := f.Marshal(); !bytes.Equal(got, erwartet) {
				t.Fatalf("kodiert falsch: %d Bytes statt %d", len(got), len(erwartet))
			}
			zurueck, err := NewReader(bytes.NewReader(erwartet), 0).Next()
			if err != nil {
				t.Fatal(err)
			}
			if zurueck.Stream != f.Stream || zurueck.Kind != f.Kind || !bytes.Equal(zurueck.Payload, nutzlast) {
				t.Fatalf("dekodiert falsch: %+v", zurueck)
			}
		})
	}
}

func TestVektorenAblehnungen(t *testing.T) {
	v := ladeVektoren(t)
	if len(v.Refusals) == 0 {
		t.Fatal("keine Ablehnungs-Vektoren")
	}
	for _, av := range v.Refusals {
		t.Run(av.Name, func(t *testing.T) {
			roh := append(hexBytes(t, av.BytesHex), wiederhole(av.BytesRepeat)...)
			_, err := NewReader(bytes.NewReader(roh), av.MaxPayload).Next()
			var r *Refusal
			if !errors.As(err, &r) || r.Reason != av.Reason {
				t.Fatalf("Fehler %v, erwartet %s", err, av.Reason)
			}
		})
	}
}

func TestVektorenHandshake(t *testing.T) {
	v := ladeVektoren(t)
	for _, hv := range v.Handshakes {
		t.Run(hv.Name, func(t *testing.T) {
			h, err := ParseHandshake(hv.Line)
			if hv.Accepted {
				if err != nil || hv.Read == nil || h != *hv.Read {
					t.Fatalf("got %+v, %v", h, err)
				}
				return
			}
			var r *Refusal
			if !errors.As(err, &r) || r.Reason != hv.Reason {
				t.Fatalf("Fehler %v, erwartet %s", err, hv.Reason)
			}
		})
	}
	for _, nv := range v.Negotiations {
		t.Run(nv.Name, func(t *testing.T) {
			minor, err := Negotiate(nv.Host, nv.Child)
			if nv.Accepted {
				if err != nil || minor != nv.Minor {
					t.Fatalf("minor %d, %v", minor, err)
				}
				return
			}
			var r *Refusal
			if !errors.As(err, &r) || r.Reason != nv.Reason {
				t.Fatalf("Fehler %v, erwartet %s", err, nv.Reason)
			}
		})
	}
}

func TestEndeZwischenRahmen(t *testing.T) {
	if _, err := NewReader(bytes.NewReader(nil), 0).Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("leerer Kanal: %v", err)
	}
}
