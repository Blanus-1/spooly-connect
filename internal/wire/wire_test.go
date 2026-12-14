package wire

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"testing"
	"time"
)

func TestRahmenBeispiel(t *testing.T) {
	// Das Beispiel aus der Beschreibung: Control auf Strom 1 mit "{}".
	f := Control(1, []byte("{}"))
	want := []byte{0, 0, 0, 2, 0, 0, 0, 1, 1, '{', '}'}
	if got := f.Marshal(); !bytes.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestLeserLehntAb(t *testing.T) {
	faelle := map[string][]byte{
		ReasonStreamZero:  {0, 0, 0, 0, 0, 0, 0, 0, 3},
		ReasonUnknownKind: {0, 0, 0, 0, 0, 0, 0, 1, 9},
		ReasonCreditZero:  {0, 0, 0, 4, 0, 0, 0, 2, 5, 0, 0, 0, 0},
		ReasonEndPayload:  {0, 0, 0, 1, 0, 0, 0, 1, 3, 0},
		ReasonTruncated:   {0, 0, 0},
	}
	for grund, roh := range faelle {
		_, err := NewReader(bytes.NewReader(roh), 0).Next()
		var r *Refusal
		if !errors.As(err, &r) || r.Reason != grund {
			t.Errorf("%s: %v", grund, err)
		}
	}
}

func TestLeserBleibtKaputt(t *testing.T) {
	roh := append([]byte{0, 0, 0, 0, 0, 0, 0, 0, 3}, Control(1, []byte("{}")).Marshal()...)
	r := NewReader(bytes.NewReader(roh), 0)
	if _, err := r.Next(); err == nil {
		t.Fatal("erste Ablehnung fehlt")
	}
	if _, err := r.Next(); err == nil {
		t.Fatal("nach einer Ablehnung darf nichts mehr gelesen werden")
	}
}

func TestSchreiberPrueft(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteFrame(&buf, Frame{Stream: 0, Kind: KindEnd}); err == nil {
		t.Error("Strom 0 geschrieben")
	}
	if err := WriteFrame(&buf, Frame{Stream: 1, Kind: KindData, Payload: make([]byte, MaxData+1)}); err == nil {
		t.Error("zu großer Datenrahmen geschrieben")
	}
	if buf.Len() != 0 {
		t.Errorf("%d Bytes trotz Ablehnung", buf.Len())
	}
}

func TestHandshakeZeile(t *testing.T) {
	zeile := Mine().Line()
	if zeile != `{"protocol":1,"min_minor":0,"max_minor":0,"address":"stdio"}`+"\n" {
		t.Fatalf("Zeile: %q", zeile)
	}
	if h, err := ParseHandshake(zeile); err != nil || h != Mine() {
		t.Fatalf("zurückgelesen: %+v %v", h, err)
	}
}

// bufPipe ist ein Kanal ohne Obergrenze, damit im Test kein Schreiber wartet.
type bufPipe struct {
	mu   sync.Mutex
	cond *sync.Cond
	buf  []byte
	zu   bool
}

func neuePipe() *bufPipe {
	p := &bufPipe{}
	p.cond = sync.NewCond(&p.mu)
	return p
}

func (p *bufPipe) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.buf = append(p.buf, b...)
	p.cond.Broadcast()
	return len(b), nil
}

func (p *bufPipe) Read(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for len(p.buf) == 0 && !p.zu {
		p.cond.Wait()
	}
	if len(p.buf) == 0 {
		return 0, io.EOF
	}
	n := copy(b, p.buf)
	p.buf = p.buf[n:]
	return n, nil
}

func (p *bufPipe) Close() error {
	p.mu.Lock()
	p.zu = true
	p.cond.Broadcast()
	p.mu.Unlock()
	return nil
}

// testHost spielt die Gegenseite.
type testHost struct {
	t    *testing.T
	zum  *bufPipe
	vom  *Reader
	conn *Conn
	ende chan error
}

func starte(t *testing.T) *testHost {
	t.Helper()
	zumKind, vomKind := neuePipe(), neuePipe()
	c := NewConn(zumKind, vomKind, nil)
	h := &testHost{t: t, zum: zumKind, vom: NewReader(vomKind, 0), conn: c, ende: make(chan error, 1)}
	go func() { h.ende <- c.Serve(context.Background()) }()
	t.Cleanup(func() { _ = zumKind.Close() })
	return h
}

func (h *testHost) schicke(f Frame) {
	h.t.Helper()
	if err := WriteFrame(h.zum, f); err != nil {
		h.t.Fatal(err)
	}
}

func (h *testHost) schickeJSON(stream uint32, v any) {
	h.t.Helper()
	roh, err := json.Marshal(v)
	if err != nil {
		h.t.Fatal(err)
	}
	h.schicke(Control(stream, roh))
}

func (h *testHost) lese() Frame {
	h.t.Helper()
	f, err := h.vom.Next()
	if err != nil {
		h.t.Fatalf("lesen: %v", err)
	}
	return f
}

func (h *testHost) leseAntwort(stream uint32) envelope {
	h.t.Helper()
	f := h.lese()
	if f.Kind != KindControl || f.Stream != stream {
		h.t.Fatalf("erwartet Control auf %d, bekam %+v", stream, f)
	}
	var e envelope
	if err := json.Unmarshal(f.Payload, &e); err != nil {
		h.t.Fatal(err)
	}
	return e
}

func abbruchNach(t *testing.T, d time.Duration) func() {
	timer := time.AfterFunc(d, func() { panic("Test hängt") })
	return func() { timer.Stop() }
}

func TestPingInfoUndUnbekannteMethode(t *testing.T) {
	defer abbruchNach(t, 20*time.Second)()
	h := starte(t)
	h.conn.Handle(MethodInfo, func(context.Context, json.RawMessage) (any, error) {
		return Info{Name: "x", Version: "1.0.0", Contract: "1.1.0"}, nil
	})

	h.schickeJSON(1, map[string]any{"jsonrpc": "2.0", "id": 7, "method": MethodPing})
	if e := h.leseAntwort(1); string(e.ID) != "7" || string(e.Result) != "null" || e.Error != nil {
		t.Fatalf("ping: %+v", e)
	}

	h.schickeJSON(3, map[string]any{"jsonrpc": "2.0", "id": "a", "method": MethodInfo})
	e := h.leseAntwort(3)
	var info Info
	if err := json.Unmarshal(e.Result, &info); err != nil || info.Name != "x" {
		t.Fatalf("info: %+v %v", e, err)
	}
	// Der Host beendet seine Hälfte, wir antworten mit unserem Ende.
	h.schicke(End(3))
	if f := h.lese(); f.Kind != KindEnd || f.Stream != 3 {
		t.Fatalf("erwartet End auf 3, bekam %+v", f)
	}

	h.schickeJSON(5, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "gibt.es.nicht"})
	if e := h.leseAntwort(5); e.Error == nil || e.Error.Code != CodeNoMethod {
		t.Fatalf("unbekannt: %+v", e)
	}
}

func TestHandlerFehlerUndAbsturz(t *testing.T) {
	defer abbruchNach(t, 20*time.Second)()
	h := starte(t)
	h.conn.Handle("a", func(context.Context, json.RawMessage) (any, error) {
		return nil, &RPCError{Code: CodeInvalidParams, Message: "kaputt"}
	})
	h.conn.Handle("b", func(context.Context, json.RawMessage) (any, error) {
		panic("boom")
	})

	h.schickeJSON(1, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "a"})
	if e := h.leseAntwort(1); e.Error == nil || e.Error.Code != CodeInvalidParams {
		t.Fatalf("a: %+v", e)
	}
	h.schickeJSON(3, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "b"})
	if e := h.leseAntwort(3); e.Error == nil || e.Error.Code != CodeInternal {
		t.Fatalf("b: %+v", e)
	}
}

func TestShutdownBeendetSitzung(t *testing.T) {
	defer abbruchNach(t, 20*time.Second)()
	h := starte(t)
	h.conn.Handle(MethodShutdown, func(context.Context, json.RawMessage) (any, error) { return nil, nil })
	h.schickeJSON(1, map[string]any{"jsonrpc": "2.0", "id": 1, "method": MethodShutdown})
	if e := h.leseAntwort(1); e.Error != nil {
		t.Fatalf("shutdown: %+v", e)
	}
	if err := <-h.ende; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

func TestCallAnDenHost(t *testing.T) {
	defer abbruchNach(t, 20*time.Second)()
	h := starte(t)

	var got Device
	fertig := make(chan error, 1)
	go func() {
		fertig <- NewHost(h.conn).conn.Call(context.Background(), "device.get", DeviceParams{ID: "d1"}, &got)
	}()

	// Zuerst Platz für Daten, dann der Aufruf, auf einem geraden Strom.
	if f := h.lese(); f.Kind != KindCredit || f.Stream != 2 || Grant(f) != MaxData {
		t.Fatalf("erster Rahmen: %+v", f)
	}
	e := h.leseAntwort(2)
	if e.Method != "device.get" || string(e.ID) != "1" {
		t.Fatalf("aufruf: %+v", e)
	}
	h.schickeJSON(2, map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"id": "d1", "name": "Core One"}})
	if err := <-fertig; err != nil {
		t.Fatal(err)
	}
	if got.Name != "Core One" {
		t.Fatalf("Ergebnis: %+v", got)
	}
	if f := h.lese(); f.Kind != KindEnd || f.Stream != 2 {
		t.Fatalf("Ende fehlt: %+v", f)
	}
}

func TestCallMitFehler(t *testing.T) {
	defer abbruchNach(t, 20*time.Second)()
	h := starte(t)
	fertig := make(chan error, 1)
	go func() { fertig <- h.conn.Call(context.Background(), "device.get", nil, nil) }()
	h.lese()
	h.leseAntwort(2)
	h.schickeJSON(2, map[string]any{"jsonrpc": "2.0", "id": 1, "error": map[string]any{"code": 2000, "message": "nein"}})
	err := <-fertig
	var r *RPCError
	if !errors.As(err, &r) || r.Code != 2000 {
		t.Fatalf("Fehler: %v", err)
	}
}

func TestStromLiefertZeilen(t *testing.T) {
	defer abbruchNach(t, 20*time.Second)()
	h := starte(t)

	var zeilen []string
	fertig := make(chan error, 1)
	go func() {
		fertig <- h.conn.Stream(context.Background(), "bus.subscribe", SubscribeParams{}, func(b []byte) error {
			zeilen = append(zeilen, string(b))
			return nil
		})
	}()

	h.lese() // Platz
	e := h.leseAntwort(2)
	if e.Method != "bus.subscribe" {
		t.Fatalf("aufruf: %+v", e)
	}
	h.schicke(Frame{Stream: 2, Kind: KindData, Payload: []byte("{\"a\":1}\n{\"b\"")})
	// Gelesene Bytes gibt der Strom als Guthaben zurück.
	if f := h.lese(); f.Kind != KindCredit || f.Stream != 2 || Grant(f) != 12 {
		t.Fatalf("Guthaben: %+v", f)
	}
	h.schicke(Frame{Stream: 2, Kind: KindData, Payload: []byte(":2}\n")})
	h.schicke(End(2))
	h.schickeJSON(2, map[string]any{"jsonrpc": "2.0", "id": 1, "result": nil})

	if err := <-fertig; err != nil {
		t.Fatal(err)
	}
	if len(zeilen) != 2 || zeilen[0] != `{"a":1}` || zeilen[1] != `{"b":2}` {
		t.Fatalf("Zeilen: %q", zeilen)
	}
}

func TestHostSchicktZuViel(t *testing.T) {
	defer abbruchNach(t, 20*time.Second)()
	h := starte(t)
	go func() { _ = h.conn.Call(context.Background(), "x", nil, nil) }()
	h.lese()
	h.leseAntwort(2)
	h.schicke(Frame{Stream: 2, Kind: KindData, Payload: make([]byte, MaxData)})
	h.schicke(Frame{Stream: 2, Kind: KindData, Payload: []byte("zu viel")})
	if err := <-h.ende; err == nil {
		t.Fatal("Überschreitung des Guthabens blieb folgenlos")
	}
}
