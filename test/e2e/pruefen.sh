#!/usr/bin/env bash
# Prüft, was die Erweiterung an Fake-Spooly gemeldet hat. Nur in der CI.
set -uo pipefail
source "$(dirname "$0")/lib.sh"

fehler=0
ok() { echo "ok: $*"; }
schlecht() { echo "::error::$*"; fehler=1; }

core=$(schluessel '^core.?one')
mmu=$(schluessel '^mk4s')

# 1. Drucker angemeldet, mit Modell und Seriennummer
if [ -n "${core}" ] && protokoll | jq -e --arg k "${core}" '[.[] | select(.methode == "POST" and (.pfad | endswith("/lan/prusa-connect/printers")) and .body.key == $k and (.body.serial | startswith("E2ECORE")) and (.body.name | length > 0))] | length > 0' > /dev/null; then
  ok "Core One angemeldet (Schlüssel ${core})"
else
  schlecht "Core One nicht mit Modell COREONE und Seriennummer E2ECORE angemeldet"
fi
if [ -n "${mmu}" ]; then
  ok "MK4S angemeldet (Schlüssel ${mmu})"
else
  schlecht "MK4S mit MMU3 nicht angemeldet"
fi

# 2. Stand mit heads_state und tag_uid beim Core One
if [ -n "${core}" ] && protokoll | jq -e --arg k "${core}" '[.[] | select(.methode == "POST" and (.pfad | endswith("/printers/" + $k + "/state"))) | .body.heads_state[]? | select((.tag_uid // "") != "")] | length > 0' > /dev/null; then
  ok "Stand mit tag_uid"
else
  schlecht "Kein Stand mit heads_state und tag_uid vom Core One"
fi

# 3. Ein beendeter Druck mit Messwerten
if [ -n "${core}" ] && gemessener_druck "${core}"; then
  ok "Druck completed mit gemessen (odometer oder tag)"
  protokoll | jq -c --arg k "${core}" '[.[] | select(.pfad | endswith("/printers/" + $k + "/state")) | .body.jobs[]?]'
else
  schlecht "Kein beendeter Druck mit gemessenen Gramm vom Core One"
fi

# 4. MMU3: fünf Plätze und ein Druck
if [ -n "${mmu}" ]; then
  if protokoll | jq -e --arg k "${mmu}" '[.[] | select(.pfad | endswith("/printers/" + $k + "/state")) | .body.heads_state | length] | any(. == 5)' > /dev/null; then
    ok "MK4S meldet fünf Plätze"
  else
    schlecht "MK4S meldet keine fünf Plätze"
  fi
  if gemessener_druck "${mmu}"; then ok "MK4S mit gemessenem Druck"; else schlecht "MK4S ohne gemessenen Druck"; fi
fi

# 5. Die Routen des Moduls lesen aus Fake-Spooly (Abschnitt 6 und API v1)
for pfad in status konto spulen plaetze jobs karte wartung; do
  code=$(api -o "${RUN}/modul-${pfad}.json" -w '%{http_code}' "${URL}/api/v1/modules/${NS}/${pfad}")
  if [ "${code}" = 200 ]; then ok "Route /${pfad}"; else schlecht "Route /${pfad} antwortet ${code}"; fi
done
if jq -e '[.. | strings | select(test("48"))] | length > 0' "${RUN}/modul-spulen.json" > /dev/null; then
  ok "Spule #48 in /spulen"
else
  schlecht "Spule #48 fehlt in /spulen"
fi

# 6. Was die Bedienung in Connect bei Fake-Spooly ausgelöst hat (bedienen.cjs)
slot="slot_${mmu:0:8}"
if protokoll | jq -e --arg p "/api/v1/slots/${slot}_5" '[.[] | select(.methode == "PUT" and .pfad == $p and .status == 200 and .body.spool_id == "sp_61")] | length == 1' > /dev/null; then
  ok "Leerer Platz 5 angetippt, Spule #61 gewählt: PUT /slots"
else
  schlecht "Kein PUT /slots für Platz 5 mit sp_61"
fi
if protokoll | jq -e '[.[] | select(.methode == "POST" and .pfad == "/api/v1/spools" and .status == 200 and .body.material == "PLA" and .body.color_hex == "#C0172F" and .body.remaining_grams == 700 and .body.name == "E2E Spule")] | length == 1' > /dev/null; then
  ok "Neue Spule angelegt: POST /spools"
else
  schlecht "Kein POST /spools mit der neuen Spule"
fi
if protokoll | jq -e --arg p "/api/v1/slots/${slot}_3" '[.[] | select(.methode == "PUT" and .pfad == $p and .status == 200 and .body.spool_id == "sp_63")] | length == 1' > /dev/null; then
  ok "Neue Spule #63 in Platz 3 eingesetzt: PUT /slots"
else
  schlecht "Kein PUT /slots für Platz 3 mit der neuen Spule"
fi
if protokoll | jq -e '[.[] | select(.methode == "POST" and .pfad == "/api/v1/spools" and .status == 403)] | length == 1' > /dev/null; then
  ok "Gratis-Limit: POST /spools mit 403"
else
  schlecht "Kein abgelehntes POST /spools beim vollen Gratis-Konto"
fi
if protokoll | jq -e '[.[] | select(.methode == "POST" and (.pfad | test("^/api/v1/maintenance/tasks/.+/complete$")) and .status == 200)] | length == 1' > /dev/null &&
  protokoll | jq -e '[.[] | select(.methode == "POST" and (.pfad | test("^/api/v1/lan/prusa-connect/changes/[0-9]+/undo$")) and .status == 200)] | length == 1' > /dev/null; then
  ok "Wartung erledigt und zurückgenommen: complete, undo"
else
  schlecht "Wartung: complete und undo fehlen im Protokoll"
fi

exit "${fehler}"
