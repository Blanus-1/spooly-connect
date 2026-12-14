package wire

import (
	"context"
	"encoding/json"
	"time"
)

// Host fasst die Aufrufe zusammen, die dieses Modul an Connect richtet.
type Host struct {
	conn *Conn
}

// NewHost bindet die Aufrufe an eine Sitzung.
func NewHost(c *Conn) *Host {
	return &Host{conn: c}
}

// Devices holt alle Geräte, seitenweise.
func (h *Host) Devices(ctx context.Context) ([]Device, error) {
	var alle []Device
	offset := 0
	for {
		var seite DevicePage
		if err := h.conn.Call(ctx, "device.list", ListParams{Limit: 200, Offset: offset}, &seite); err != nil {
			return nil, err
		}
		alle = append(alle, seite.Items...)
		offset += len(seite.Items)
		if len(seite.Items) == 0 || offset >= seite.Total {
			return alle, nil
		}
	}
}

// Device holt ein Gerät samt Zustandsbaum.
func (h *Host) Device(ctx context.Context, id string) (Device, error) {
	var d Device
	err := h.conn.Call(ctx, "device.get", DeviceParams{ID: id}, &d)
	return d, err
}

// JobHistory holt eine Seite beendeter Drucke eines Geräts, neueste zuerst.
// from begrenzt das Ende des Drucks nach unten.
func (h *Host) JobHistory(ctx context.Context, id string, from time.Time, cursor string) (JobPage, error) {
	p := JobHistoryParams{ID: id, Limit: 100, Cursor: cursor}
	if !from.IsZero() {
		p.From = &from
	}
	var seite JobPage
	err := h.conn.Call(ctx, "device.job_history", p, &seite)
	return seite, err
}

// StorageStat fragt die Dateiangaben eines Server-Speichers ab.
func (h *Host) StorageStat(ctx context.Context, storage, path string) (FileInfo, error) {
	var info FileInfo
	err := h.conn.Call(ctx, "storage.stat", StatParams{Storage: storage, Path: path}, &info)
	return info, err
}

// CallRoute ruft die Route eines anderen Moduls auf, etwa von Materials.
func (h *Host) CallRoute(ctx context.Context, module, method, path, query string) (RouteAnswer, error) {
	var a RouteAnswer
	err := h.conn.Call(ctx, "routes.call", RouteCall{Module: module, Method: method, Path: path, Query: query}, &a)
	return a, err
}

// Subscribe liest den Ereignisstrom. Jedes Fenster geht an onWindow, bis ctx
// endet, der Host aufhört oder onWindow einen Fehler gibt.
func (h *Host) Subscribe(ctx context.Context, p SubscribeParams, onWindow func(Window) error) error {
	return h.conn.Stream(ctx, "bus.subscribe", p, func(line []byte) error {
		var w Window
		if err := json.Unmarshal(line, &w); err != nil {
			return err
		}
		return onWindow(w)
	})
}
