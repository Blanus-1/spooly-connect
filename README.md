# Spooly for Prusa Connect

An extension for [Prusa Connect](https://github.com/prusa3d/prusa-connect) (the
local server) that links your printers to [Spooly](https://spooly.eu), a
filament inventory. After a print, Spooly takes the grams the print used from
the right spool. Nobody has to type anything in.

Early beta. The process half is here. The page inside Connect (pairing,
spools, grams per print) follows.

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

No files, no camera images, nothing from other modules. The tokens, the queue
and the state are stored in the module's data folder in Connect. The token file
is only readable by the process.

## Build

```
go build .
go test ./...
```

Go standard library only. The wire protocol is implemented from the public
description in `internal/wire`. The tests fetch the conformance vectors of
Prusa Connect at a fixed commit and skip themselves without network.

## Licence

MIT, see [LICENSE](LICENSE). Built on Prusa Connect by Prusa Research a.s., see
[NOTICE](NOTICE).
