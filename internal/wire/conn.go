package wire

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"strconv"
	"sync"
	"time"
)

// Methoden, die jedes Kind beantwortet.
const MethodInfo = "plugin.info"
const MethodShutdown = "plugin.shutdown"
const MethodPing = "plugin.ping"
const MethodConfigure = "plugin.configure"

// Methode, mit der der Host die HTTP-Routen des Moduls aufruft.
const MethodServe = "routes.serve"

// Fehlercodes aus JSON-RPC.
const (
	CodeNoMethod      = -32601
	CodeInvalidParams = -32602
	CodeInternal      = -32603
	CodeTooLarge      = -32001
)

// ErrClosed kommt zurück, wenn die Verbindung zum Host beendet ist.
var ErrClosed = errors.New("wire: Verbindung beendet")

func (e *RPCError) Error() string {
	return fmt.Sprintf("rpc-fehler %d: %s", e.Code, e.Message)
}

// Handler beantwortet einen Aufruf des Hosts. Ein *RPCError bestimmt Code und
// Text der Antwort, jeder andere Fehler wird zu CodeInternal.
type Handler func(ctx context.Context, params json.RawMessage) (any, error)

// Conn ist eine Sitzung über stdin und stdout. Der Host öffnet ungerade
// Ströme, wir die geraden.
type Conn struct {
	in       *Reader
	out      io.Writer
	wmu      sync.Mutex
	handlers map[string]Handler
	logf     *log.Logger
	window   uint32

	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	streams map[uint32]*stream
	next    uint32

	jobs sync.WaitGroup
	done chan struct{}
	once sync.Once
	err  error
}

// NewConn baut eine Sitzung. logf darf nil sein.
func NewConn(in io.Reader, out io.Writer, logf *log.Logger) *Conn {
	if logf == nil {
		logf = log.New(io.Discard, "", 0)
	}
	c := &Conn{out: out, logf: logf, window: MaxData, next: 2}
	c.in = NewReader(in, 0)
	c.handlers = map[string]Handler{}
	c.streams = map[uint32]*stream{}
	c.done = make(chan struct{})
	c.ctx, c.cancel = context.WithCancel(context.Background())
	return c
}

// Handle meldet den Handler für eine Methode an. Nur vor Serve aufrufen.
func (c *Conn) Handle(method string, h Handler) {
	c.handlers[method] = h
}

// Serve liest, bis der Host den Kanal schließt, plugin.shutdown kommt oder
// ctx endet. Ein sauberes Ende gibt nil zurück.
func (c *Conn) Serve(ctx context.Context) error {
	go c.readLoop()
	select {
	case <-c.done:
	case <-ctx.Done():
		c.stop(ctx.Err())
	}
	c.cancel()

	warten := make(chan struct{})
	go func() {
		c.jobs.Wait()
		close(warten)
	}()
	select {
	case <-warten:
	case <-time.After(3 * time.Second):
	}
	return c.Err()
}

// Err sagt, warum die Sitzung endete. Solange sie läuft, ist es nil.
func (c *Conn) Err() error {
	select {
	case <-c.done:
		return c.err
	default:
		return nil
	}
}

// Done wird geschlossen, wenn die Sitzung endet.
func (c *Conn) Done() <-chan struct{} {
	return c.done
}

func (c *Conn) stop(err error) {
	c.once.Do(func() {
		c.err = err
		close(c.done)
	})
}

func (c *Conn) readLoop() {
	for {
		f, err := c.in.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = nil
			}
			c.stop(err)
			return
		}
		if err := c.dispatch(f); err != nil {
			c.stop(err)
			return
		}
	}
}

func (c *Conn) dispatch(f Frame) error {
	st, err := c.streamFor(f)
	if err != nil || st == nil {
		return err
	}
	switch f.Kind {
	case KindControl:
		return c.control(st, f.Payload)
	case KindData:
		return st.deliver(f.Payload)
	case KindEnd:
		st.peerEnded()
	case KindReset:
		st.fail(fmt.Errorf("strom %d vom Host zurückgesetzt: %s", f.Stream, f.Payload))
		c.release(st.id)
	case KindCredit:
		// Wir schicken nie Daten, ein Guthaben des Hosts brauchen wir nicht.
	}
	return nil
}

func (c *Conn) streamFor(f Frame) (*stream, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if st, ok := c.streams[f.Stream]; ok {
		return st, nil
	}
	if f.Stream%2 == 0 {
		// Gerade Nummern vergeben wir selbst. Alles unter next ist schon
		// freigegeben, ein später Rahmen dazu ist harmlos.
		if f.Stream < c.next {
			return nil, nil
		}
		return nil, fmt.Errorf("strom %d: der Host benutzt unsere Nummern", f.Stream)
	}
	if f.Kind != KindControl && f.Kind != KindCredit {
		return nil, fmt.Errorf("strom %d beginnt mit einem Rahmen der Art %d", f.Stream, f.Kind)
	}
	st := newStream(c, f.Stream)
	c.streams[f.Stream] = st
	return st, nil
}

func (c *Conn) release(id uint32) {
	c.mu.Lock()
	delete(c.streams, id)
	c.mu.Unlock()
}

func (c *Conn) control(st *stream, payload []byte) error {
	if len(payload) > 0 && payload[0] == '[' {
		return errors.New("wire: JSON-RPC-Stapel sind nicht erlaubt")
	}
	var e envelope
	if err := json.Unmarshal(payload, &e); err != nil {
		return fmt.Errorf("strom %d: kein JSON-RPC-Objekt: %w", st.id, err)
	}
	if e.JSONRPC != "2.0" {
		return fmt.Errorf("strom %d: jsonrpc ist nicht 2.0", st.id)
	}
	if e.Method != "" {
		c.request(st, e)
		return nil
	}
	if e.ID == nil {
		return fmt.Errorf("strom %d: weder Aufruf noch Antwort", st.id)
	}
	st.answered(e)
	return nil
}

// request beantwortet plugin.ping gleich im Lesepfad, damit ein hängender
// Handler den Herzschlag nicht aufhält. Alles andere läuft in eigener Routine.
func (c *Conn) request(st *stream, e envelope) {
	if e.Method == MethodPing {
		if e.ID != nil {
			c.reply(st, e.ID, nil, nil)
		}
		return
	}
	st.mu.Lock()
	st.serving++
	st.mu.Unlock()
	c.jobs.Add(1)
	go func() {
		defer c.jobs.Done()
		c.answer(st, e)
		st.served()
	}()
}

func (c *Conn) answer(st *stream, e envelope) {
	notify := e.ID == nil
	h, ok := c.handlers[e.Method]
	if !ok {
		if !notify {
			c.reply(st, e.ID, nil, &RPCError{Code: CodeNoMethod, Message: "unbekannte Methode " + e.Method})
		}
		return
	}
	result, err := c.invoke(h, e.Params)
	if notify {
		return
	}
	var fail *RPCError
	if err != nil && !errors.As(err, &fail) {
		fail = &RPCError{Code: CodeInternal, Message: err.Error()}
	}
	c.reply(st, e.ID, result, fail)
	if e.Method == MethodShutdown {
		c.stop(nil)
	}
}

func (c *Conn) invoke(h Handler, params json.RawMessage) (result any, err error) {
	defer func() {
		if r := recover(); r != nil {
			c.logf.Printf("handler abgestürzt: %v", r)
			err = errors.New("interner Fehler")
		}
	}()
	return h(c.ctx, params)
}

func (c *Conn) reply(st *stream, id json.RawMessage, result any, fail *RPCError) {
	r := response{JSONRPC: "2.0", ID: id, Error: fail}
	if fail == nil {
		roh, err := json.Marshal(result)
		if err != nil {
			r.Error = &RPCError{Code: CodeInternal, Message: "Antwort nicht kodierbar"}
		} else {
			r.Result = roh
		}
	}
	payload, err := json.Marshal(r)
	if err == nil && len(payload) > DefaultCap {
		r = response{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: CodeTooLarge, Message: "Antwort zu groß"}}
		payload, err = json.Marshal(r)
	}
	if err != nil {
		c.logf.Printf("antwort nicht kodierbar: %v", err)
		return
	}
	if err := c.write(Control(st.id, payload)); err != nil {
		c.logf.Printf("antwort nicht gesendet: %v", err)
	}
}

func (c *Conn) write(f Frame) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	err := WriteFrame(c.out, f)
	var ablehnung *Refusal
	if err != nil && !errors.As(err, &ablehnung) {
		c.stop(err)
	}
	return err
}

// open vergibt den nächsten geraden Strom und gibt dem Host gleich Platz für
// ein Fenster Daten.
func (c *Conn) open() (*stream, error) {
	select {
	case <-c.done:
		return nil, ErrClosed
	default:
	}
	c.mu.Lock()
	if c.next > 0xFFFFFFF0 {
		c.mu.Unlock()
		return nil, ErrClosed
	}
	id := c.next
	c.next += 2
	st := newStream(c, id)
	st.mine = true
	st.granted = c.window
	c.streams[id] = st
	c.mu.Unlock()

	if err := c.write(Credit(id, c.window)); err != nil {
		c.release(id)
		return nil, err
	}
	return st, nil
}

// Call ruft eine Methode des Hosts auf einem eigenen Strom auf und legt das
// Ergebnis in result ab (kann nil sein).
func (c *Conn) Call(ctx context.Context, method string, params, result any) error {
	st, err := c.open()
	if err != nil {
		return err
	}
	defer st.close()
	return st.call(ctx, method, params, result)
}

// Stream ruft eine Methode auf, die über den Strom zeilenweise JSON liefert
// (bus.subscribe), und gibt jede Zeile an line. Es kehrt zurück, wenn der Host
// fertig ist, ctx endet oder line einen Fehler meldet.
func (c *Conn) Stream(ctx context.Context, method string, params any, line func([]byte) error) error {
	st, err := c.open()
	if err != nil {
		return err
	}
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()

	gelesen := make(chan error, 1)
	go func() {
		err := st.lines(line)
		if err != nil {
			cancel()
		}
		gelesen <- err
	}()

	aufruf := st.call(cctx, method, params, nil)
	st.close()
	if err := <-gelesen; err != nil {
		return err
	}
	return aufruf
}

// stream ist ein Gespräch innerhalb der Verbindung.
type stream struct {
	conn *Conn
	id   uint32
	gone chan struct{}

	mu      sync.Mutex
	wake    chan struct{}
	buf     []byte
	mine    bool
	granted uint32
	ended   bool
	sentEnd bool
	failed  error
	serving int
	calls   map[string]chan envelope
	lastID  uint64
}

func newStream(c *Conn, id uint32) *stream {
	return &stream{
		conn:  c,
		id:    id,
		gone:  make(chan struct{}),
		wake:  make(chan struct{}),
		calls: map[string]chan envelope{},
	}
}

// signal weckt wartende Leser. Der Aufrufer hält mu.
func (s *stream) signal() {
	close(s.wake)
	s.wake = make(chan struct{})
}

func (s *stream) deliver(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.mine {
		// Auf Strömen des Hosts erwarten wir keine Daten.
		return nil
	}
	if uint32(len(data)) > s.granted {
		return fmt.Errorf("strom %d: der Host schickt mehr, als wir erlaubt haben", s.id)
	}
	s.granted -= uint32(len(data))
	s.buf = append(s.buf, data...)
	s.signal()
	return nil
}

func (s *stream) answered(e envelope) {
	s.mu.Lock()
	ch := s.calls[string(e.ID)]
	s.mu.Unlock()
	if ch != nil {
		select {
		case ch <- e:
		default:
		}
	}
}

func (s *stream) peerEnded() {
	s.mu.Lock()
	s.ended = true
	s.signal()
	s.mu.Unlock()
	s.finish()
}

func (s *stream) served() {
	s.mu.Lock()
	s.serving--
	s.mu.Unlock()
	s.finish()
}

// finish beendet unsere Hälfte und gibt einen Strom des Hosts frei, sobald
// der Host fertig ist und kein Handler mehr läuft.
func (s *stream) finish() {
	s.mu.Lock()
	if s.mine || !s.ended || s.serving > 0 || s.failed != nil {
		s.mu.Unlock()
		return
	}
	senden := !s.sentEnd
	s.sentEnd = true
	s.mu.Unlock()

	if senden {
		_ = s.conn.write(End(s.id))
	}
	s.conn.release(s.id)
}

func (s *stream) fail(err error) {
	s.mu.Lock()
	if s.failed == nil {
		s.failed = err
		close(s.gone)
	}
	s.signal()
	s.mu.Unlock()
}

// close beendet einen eigenen Strom. Was schon gepuffert ist, bleibt lesbar.
func (s *stream) close() {
	s.mu.Lock()
	senden := !s.sentEnd && s.failed == nil
	s.sentEnd = true
	s.ended = true
	s.signal()
	s.mu.Unlock()

	if senden {
		_ = s.conn.write(End(s.id))
	}
	s.conn.release(s.id)
}

func (s *stream) call(ctx context.Context, method string, params, result any) error {
	var roh json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return err
		}
		roh = b
	}

	s.mu.Lock()
	s.lastID++
	id := strconv.FormatUint(s.lastID, 10)
	ch := make(chan envelope, 1)
	s.calls[id] = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.calls, id)
		s.mu.Unlock()
	}()

	payload, err := json.Marshal(request{JSONRPC: "2.0", Method: method, Params: roh, ID: json.RawMessage(id)})
	if err != nil {
		return err
	}
	if err := s.conn.write(Control(s.id, payload)); err != nil {
		return err
	}

	select {
	case e := <-ch:
		if e.Error != nil {
			return e.Error
		}
		if result != nil && len(e.Result) > 0 && string(e.Result) != "null" {
			return json.Unmarshal(e.Result, result)
		}
		return nil
	case <-s.gone:
		return s.failed
	case <-s.conn.done:
		return ErrClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Read liefert die Datenrahmen des Hosts und gibt das Guthaben zurück, das die
// gelesenen Bytes verbraucht haben. Erst wenn der Puffer leer ist, kommt io.EOF.
func (s *stream) Read(p []byte) (int, error) {
	for {
		s.mu.Lock()
		if len(s.buf) > 0 {
			n := copy(p, s.buf)
			s.buf = s.buf[n:]
			nachgeben := !s.ended
			if nachgeben {
				s.granted += uint32(n)
			}
			s.mu.Unlock()
			if nachgeben {
				if err := s.conn.write(Credit(s.id, uint32(n))); err != nil {
					return n, err
				}
			}
			return n, nil
		}
		if s.failed != nil || s.ended {
			err := s.failed
			s.mu.Unlock()
			if err == nil {
				err = io.EOF
			}
			return 0, err
		}
		warten := s.wake
		s.mu.Unlock()

		select {
		case <-warten:
		case <-s.conn.done:
			return 0, ErrClosed
		}
	}
}

// lines gibt jede Zeile des Stroms an fn, bis der Strom endet.
func (s *stream) lines(fn func([]byte) error) error {
	sc := bufio.NewScanner(s)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		if len(sc.Bytes()) == 0 {
			continue
		}
		if err := fn(sc.Bytes()); err != nil {
			return err
		}
	}
	return sc.Err()
}
