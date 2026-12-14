package wire

import (
	"encoding/json"
	"strings"
	"time"
)

// ListParams sind die Parameter von device.list.
type ListParams struct {
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

// RPCError ist ein JSON-RPC-Fehler, wie ihn die Gegenseite schickt oder erwartet.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

type envelope struct {
	JSONRPC string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *RPCError       `json:"error"`
}

// Device ist ein Drucker, wie Connect ihn liefert. Nur die Felder, die wir brauchen.
type Device struct {
	ID        string                     `json:"id"`
	Name      string                     `json:"name"`
	Vendor    string                     `json:"vendor"`
	Model     string                     `json:"model"`
	Firmware  string                     `json:"firmware"`
	Serial    string                     `json:"serial"`
	Connected bool                       `json:"connected"`
	Retired   bool                       `json:"retired"`
	State     map[string]json.RawMessage `json:"state"`
}

// DevicePage ist eine Seite von device.list.
type DevicePage struct {
	Items []Device `json:"items"`
	Total int      `json:"total"`
}

// Job ist eine Zeile aus device.job_history.
type Job struct {
	ID          string     `json:"id"`
	Path        string     `json:"path"`
	DisplayName string     `json:"display_name"`
	Started     time.Time  `json:"started"`
	Ended       *time.Time `json:"ended"`
	Outcome     string     `json:"outcome"`
}

// JobPage ist eine Seite von device.job_history, neueste zuerst.
type JobPage struct {
	Items  []Job  `json:"items"`
	Cursor string `json:"cursor"`
}

type JobHistoryParams struct {
	ID     string     `json:"id"`
	From   *time.Time `json:"from,omitempty"`
	Limit  int        `json:"limit"`
	Cursor string     `json:"cursor,omitempty"`
}

type DeviceParams struct {
	ID string `json:"id"`
}

type SubscribeParams struct {
	Types      []string `json:"types,omitempty"`
	Resume     string   `json:"resume,omitempty"`
	IntervalMS int      `json:"interval_ms,omitempty"`
}

// Window ist ein Zeitfenster des Ereignisstroms.
type Window struct {
	Events    []json.RawMessage `json:"events"`
	Telemetry []json.RawMessage `json:"telemetry"`
	Resync    bool              `json:"resync"`
	Cursor    string            `json:"cursor"`
}

// Event ist der Umschlag (CloudEvents) eines Ereignisses.
type Event struct {
	Type    string          `json:"type"`
	Subject string          `json:"subject"`
	Source  string          `json:"source"`
	Data    json.RawMessage `json:"data"`
}

// Sample ist der Inhalt eines Telemetrie-Ereignisses.
type Sample struct {
	Path  string          `json:"path"`
	Value json.RawMessage `json:"value"`
}

// JobStarted und JobSettled sind der Inhalt von device.job.started und
// device.job.settled.
type JobStarted struct {
	JobID       string    `json:"job_id"`
	Path        string    `json:"path"`
	DisplayName string    `json:"display_name"`
	Started     time.Time `json:"started"`
}

type JobSettled struct {
	JobID             string    `json:"job_id"`
	Path              string    `json:"path"`
	DisplayName       string    `json:"display_name"`
	Started           time.Time `json:"started"`
	Ended             time.Time `json:"ended"`
	Outcome           string    `json:"outcome"`
	TimePrintingS     int64     `json:"time_printing_s"`
	TimePrintingKnown bool      `json:"time_printing_known"`
	FilamentUsedMM    float64   `json:"filament_used_mm"`
	FilamentUsedKnown bool      `json:"filament_used_known"`
}

// StatParams, FileInfo und PrintInfo: storage.stat, nur das, was wir lesen.
type StatParams struct {
	Storage string `json:"storage"`
	Path    string `json:"path"`
}

type PlanFilament struct {
	Index     int     `json:"index"`
	FilamentG float64 `json:"filament_g"`
}

type FileInfo struct {
	Print *PrintInfo `json:"print"`
}

type PrintInfo struct {
	Filaments []PlanFilament `json:"filaments"`
}

// RouteCall und RouteAnswer: routes.call an ein anderes Modul.
type RouteCall struct {
	Module string `json:"module"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Query  string `json:"query,omitempty"`
}

type RouteAnswer struct {
	Status int    `json:"status"`
	Body   []byte `json:"body"`
}

// Info ist die Antwort auf plugin.info.
type Info struct {
	Name     string          `json:"name"`
	Version  string          `json:"version"`
	Contract string          `json:"contract"`
	Serves   []string        `json:"serves,omitempty"`
	OpenAPI  json.RawMessage `json:"openapi,omitempty"`
}

// Settings sind die Parameter von plugin.configure.
type Settings struct {
	Config json.RawMessage `json:"config"`
	Grants *Grants         `json:"grants"`
}

type Grants struct {
	Data string `json:"data"`
}

// DeviceID liest die Geräte-ID aus dem Umschlag: subject ist "device:<id>",
// zur Not steht sie hinter "/device/" in der Quelle.
func (e Event) DeviceID() string {
	if id, ok := strings.CutPrefix(e.Subject, "device:"); ok {
		return id
	}
	if _, id, ok := strings.Cut(e.Source, "/device/"); ok {
		return id
	}
	return ""
}

// Namen der Ereignisse, die dieses Modul abonniert.
const TypeTelemetry = "com.prusa.connect.device.telemetry.sampled"
const TypeJobStarted = "com.prusa.connect.device.job.started"
const TypeJobSettled = "com.prusa.connect.device.job.settled"
