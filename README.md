# Spooly for Prusa Connect

An extension for [Prusa Connect](https://github.com/prusa3d/prusa-connect) (the
local server) that links your printers to [Spooly](https://spooly.eu), a
filament inventory. After a print, Spooly takes the grams the print used from
the right spool. Nobody has to type anything in.

Early beta. The extension has a process half (Go) and a page inside Connect
(Svelte, in `ui/`).

## What it does

- Reads your printers, their state and finished prints from Connect. It only
  asks for the `observe` permission and never sends a command to a printer.
- Works out how much filament each tool or MMU slot used in a print. Order of
  preference:
  1. The NFC tag's used weight (OpenPrintTag spools), `odometer_weight` or
     `odometer_e` of the tool (firmware 8 and newer).
  2. The grams the slicer wrote into the file, when Connect can read them.
  3. Nothing measured. Spooly then goes by the total length of the print.
- Keeps a queue on disk while the internet is down and sends it later.
- On the first start after pairing it also sends the prints of the last 30 days.
- Prusa printers only. Other printers Connect manages are ignored.

## What you see in Connect

- **Settings, Extensions, Spooly:** pairing with a code, a QR code and the
  link, then the state (account, printers, last contact, messages waiting) and
  Disconnect.
- **Printer, tab Spooly:** every tool or MMU slot with its spool (colour, `#ID`,
  full name, material, grams left). Tap a slot to pick another spool, swap or
  empty it, also while the printer prints. A toast lets you undo it.
- **Jobs, column Spooly:** the grams booked for a print and the spool, or the
  planned grams when nothing could be measured.
- **Page Spooly:** all spools with search, grams left and location, and links
  to Statistics, Maintenance, Labels and Orders in Spooly.
- **Take over from Materials:** reads the stock of Materials (only if it is
  installed), shows a preview and takes the spools over. A free account takes
  as many as fit, spools sitting in a printer first.

The browser part only talks to the routes of the process in this extension
(`internal/api/openapi.json`), never to spooly.eu directly.

## Install

In Connect open Settings, Extensions, pick Spooly and install it. Connect shows
what it asks for before it starts: the `observe` permission and the two
connections to `spooly.eu` and `dev.spooly.eu` listed under egress in
`module.yaml`.

## Pairing

You need a Spooly account (the free one is enough).

1. Start pairing in the module. It shows a code like `ABCD-EFGH` and a link.
2. Open the link, sign in to Spooly and confirm the code.
3. The module notices on its own. Your printers show up in Spooly.

No keys to copy. To undo it, disconnect in the module. Printers and spools
stay in your Spooly account.

## What goes to Spooly

Only after pairing, and only to `spooly.eu` (`dev.spooly.eu` if you set
`spooly_url` to it):

- per printer: name, model, serial number, firmware, state, progress and
  file name of the running print
- per tool or MMU slot: material, color, the NFC tag id and weights of the
  spool if the printer reads one
- per finished print: file name, start and end, outcome, grams per slot
- only when you open the takeover from Materials (the preview already goes to
  Spooly): name, color, grams left,
  location, note and NFC tag of those spools, and in which slot they sit
- when you pick a spool for a slot: which spool and which slot

No files, no camera images, nothing from other modules. The tokens, the queue
and the state are stored in the module's data folder in Connect. The token file
is only readable by the process.

## Build

```
go build .
go test ./...
make ui-build   # the browser part, needs pnpm and Node 22
```

The process uses the Go standard library only. The browser part is built with
Svelte and the build tooling of Prusa Connect (fetched into `.core/` at the
tag `CORE_REF` of the Makefile) and bundles `qrcode` for the pairing code. The
wire protocol is implemented from the public
description in `internal/wire`. The tests fetch the conformance vectors of
Prusa Connect at a fixed commit and skip themselves without network.

## Licence

MIT, see [LICENSE](LICENSE). Built on Prusa Connect by Prusa Research a.s., see
[NOTICE](NOTICE).
