// Package wire spricht das Plugin-Protokoll von Prusa Connect über stdin und
// stdout. Umgesetzt nach der öffentlichen Beschreibung (plugin-wire-protocol),
// nicht nach dem SDK.
package wire

import (
	"encoding/binary"
	"errors"
	"io"
)

// Kind sagt, was die Nutzlast eines Rahmens bedeutet.
type Kind uint8

const (
	KindControl Kind = 1
	KindData    Kind = 2
	KindEnd     Kind = 3
	KindReset   Kind = 4
	KindCredit  Kind = 5
)

const (
	// HeaderLen ist der feste Kopf: Länge, Strom, Art.
	HeaderLen = 9
	// MaxData ist die größte Nutzlast eines Datenrahmens.
	MaxData = 32768
	// MaxReason ist der längste Grund in einem Reset.
	MaxReason = 1024
	// DefaultCap gilt, wenn der Leser keine kleinere Grenze nennt.
	DefaultCap = 1 << 20
)

// Gründe, aus denen ein Leser einen Rahmen oder eine Handshake-Zeile ablehnt.
// Die Texte sind die der Konformitätsvektoren.
const ReasonStreamZero = "stream_zero"
const ReasonUnknownKind = "unknown_kind"
const ReasonOverCap = "payload_over_the_cap"
const ReasonOverChunk = "data_over_the_chunk"
const ReasonEndPayload = "end_carries_a_payload"
const ReasonCreditLen = "credit_length"
const ReasonCreditZero = "credit_zero"
const ReasonResetLen = "reset_over_the_limit"
const ReasonTruncated = "truncated"
const ReasonMalformed = "malformed_line"
const ReasonMinorRange = "empty_minor_range"
const ReasonAddress = "no_usable_address"
const ReasonMajors = "different_majors"
const ReasonNoMinor = "no_common_minor"

// Refusal ist eine Ablehnung mit einem der Gründe oben.
type Refusal struct {
	Reason string
}

func (r *Refusal) Error() string {
	return "wire: abgelehnt: " + r.Reason
}

func refuse(reason string) error {
	return &Refusal{Reason: reason}
}

// Frame ist ein Rahmen: Strom, Art und Nutzlast.
type Frame struct {
	Stream  uint32
	Kind    Kind
	Payload []byte
}

// Control, Credit und End bauen die Rahmen, die dieses Modul schickt.

func Control(stream uint32, payload []byte) Frame {
	return Frame{Stream: stream, Kind: KindControl, Payload: payload}
}

func Credit(stream uint32, n uint32) Frame {
	buf := make([]byte, 4)
	binary.BigEndian.PutUint32(buf, n)
	return Frame{Stream: stream, Kind: KindCredit, Payload: buf}
}

func End(stream uint32) Frame {
	return Frame{Stream: stream, Kind: KindEnd}
}

// Marshal kodiert den Rahmen mit Kopf. Prüfungen macht der Schreiber.
func (f Frame) Marshal() []byte {
	out := make([]byte, HeaderLen+len(f.Payload))
	binary.BigEndian.PutUint32(out[0:4], uint32(len(f.Payload)))
	binary.BigEndian.PutUint32(out[4:8], f.Stream)
	out[8] = byte(f.Kind)
	copy(out[HeaderLen:], f.Payload)
	return out
}

// checkHeader prüft alles, was sich aus dem Kopf allein ablehnen lässt.
func checkHeader(stream uint32, kind Kind, size uint32, limit int) error {
	switch {
	case stream == 0:
		return refuse(ReasonStreamZero)
	case kind < KindControl || kind > KindCredit:
		return refuse(ReasonUnknownKind)
	case int64(size) > int64(limit):
		return refuse(ReasonOverCap)
	}
	switch kind {
	case KindData:
		if size > MaxData {
			return refuse(ReasonOverChunk)
		}
	case KindEnd:
		if size != 0 {
			return refuse(ReasonEndPayload)
		}
	case KindReset:
		if size > MaxReason {
			return refuse(ReasonResetLen)
		}
	case KindCredit:
		if size != 4 {
			return refuse(ReasonCreditLen)
		}
	}
	return nil
}

// Reader liest Rahmen. Nach der ersten Ablehnung ist die Position im Strom
// verloren, danach kommt immer derselbe Fehler.
type Reader struct {
	src    io.Reader
	limit  int
	failed error
}

// NewReader liest von src und lehnt Nutzlasten über maxPayload ab. Mit 0 gilt
// DefaultCap.
func NewReader(src io.Reader, maxPayload int) *Reader {
	if maxPayload <= 0 {
		maxPayload = DefaultCap
	}
	return &Reader{src: src, limit: maxPayload}
}

// Next liefert den nächsten Rahmen. io.EOF heißt: Kanal zwischen zwei Rahmen
// geschlossen.
func (r *Reader) Next() (Frame, error) {
	if r.failed != nil {
		return Frame{}, r.failed
	}
	f, err := r.read()
	if err != nil && !errors.Is(err, io.EOF) {
		r.failed = err
	}
	return f, err
}

func (r *Reader) read() (Frame, error) {
	var head [HeaderLen]byte
	n, err := io.ReadFull(r.src, head[:])
	if err != nil {
		if n == 0 && errors.Is(err, io.EOF) {
			return Frame{}, io.EOF
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return Frame{}, refuse(ReasonTruncated)
		}
		return Frame{}, err
	}

	size := binary.BigEndian.Uint32(head[0:4])
	f := Frame{Stream: binary.BigEndian.Uint32(head[4:8]), Kind: Kind(head[8])}
	if err := checkHeader(f.Stream, f.Kind, size, r.limit); err != nil {
		return Frame{}, err
	}

	f.Payload = make([]byte, size)
	if _, err := io.ReadFull(r.src, f.Payload); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return Frame{}, refuse(ReasonTruncated)
		}
		return Frame{}, err
	}
	if f.Kind == KindCredit && binary.BigEndian.Uint32(f.Payload) == 0 {
		return Frame{}, refuse(ReasonCreditZero)
	}
	return f, nil
}

// Grant liest die Zahl aus einem Credit-Rahmen.
func Grant(f Frame) uint32 {
	if len(f.Payload) != 4 {
		return 0
	}
	return binary.BigEndian.Uint32(f.Payload)
}

// WriteFrame prüft den Rahmen wie ein Leser und schreibt ihn in einem Zug.
func WriteFrame(w io.Writer, f Frame) error {
	if err := checkHeader(f.Stream, f.Kind, uint32(len(f.Payload)), DefaultCap); err != nil {
		return err
	}
	if f.Kind == KindCredit && Grant(f) == 0 {
		return refuse(ReasonCreditZero)
	}
	_, err := w.Write(f.Marshal())
	return err
}
