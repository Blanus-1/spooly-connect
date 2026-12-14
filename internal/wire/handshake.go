package wire

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Das spricht dieses Modul: Major 1, Minor 0. Der Host nimmt das kleinere
// der beiden Maxima, also bleibt es bei 0, bis hier etwas anderes steht.
const (
	ProtocolMajor = 1
	MinorMin      = 0
	MinorMax      = 0
)

// MaxHandshake ist die längste Handshake-Zeile samt Zeilenumbruch.
const MaxHandshake = 4096

// Handshake ist die eine Zeile, die ein Kind vor dem ersten Rahmen auf stdout
// schreibt.
type Handshake struct {
	Protocol uint32 `json:"protocol"`
	MinMinor uint32 `json:"min_minor"`
	MaxMinor uint32 `json:"max_minor"`
	Address  string `json:"address"`
}

// Mine ist die Zeile dieses Moduls.
func Mine() Handshake {
	return Handshake{Protocol: ProtocolMajor, MinMinor: MinorMin, MaxMinor: MinorMax, Address: "stdio"}
}

// Line rendert die Zeile mit Zeilenumbruch.
func (h Handshake) Line() string {
	roh, _ := json.Marshal(h)
	return string(roh) + "\n"
}

// ParseHandshake liest eine Zeile. Unbekannte Felder werden ignoriert.
func ParseHandshake(line string) (Handshake, error) {
	line = strings.TrimSuffix(line, "\n")
	var h Handshake
	if len(line)+1 > MaxHandshake || json.Unmarshal([]byte(line), &h) != nil || h.Protocol == 0 {
		return Handshake{}, refuse(ReasonMalformed)
	}
	if h.MinMinor > h.MaxMinor {
		return Handshake{}, refuse(ReasonMinorRange)
	}
	if h.Address == "" || !utf8.ValidString(h.Address) || strings.IndexFunc(h.Address, unicode.IsControl) >= 0 {
		return Handshake{}, refuse(ReasonAddress)
	}
	return h, nil
}

// Negotiate liefert die Minor-Version, auf die sich beide einigen.
func Negotiate(host, child Handshake) (uint32, error) {
	if host.Protocol != child.Protocol {
		return 0, refuse(ReasonMajors)
	}
	minor := min(host.MaxMinor, child.MaxMinor)
	if minor < host.MinMinor || minor < child.MinMinor {
		return 0, refuse(ReasonNoMinor)
	}
	return minor, nil
}
