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
  echo "::warning::MK4S mit MMU3 nicht angemeldet"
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

# 4. MMU3: fünf Plätze und ein Druck (zunächst nur Hinweis)
if [ -n "${mmu}" ]; then
  if protokoll | jq -e --arg k "${mmu}" '[.[] | select(.pfad | endswith("/printers/" + $k + "/state")) | .body.heads_state | length] | any(. == 5)' > /dev/null; then
    ok "MK4S meldet fünf Plätze"
  else
    echo "::warning::MK4S meldet keine fünf Plätze"
  fi
  gemessener_druck "${mmu}" && ok "MK4S mit gemessenem Druck" || echo "::warning::MK4S ohne gemessenen Druck"
fi

# 5. Die Routen des Moduls lesen aus Fake-Spooly (Abschnitt 6 und API v1)
for pfad in status konto spulen plaetze jobs; do
  code=$(api -o "${RUN}/modul-${pfad}.json" -w '%{http_code}' "${URL}/api/v1/modules/${NS}/${pfad}")
  if [ "${code}" = 200 ]; then ok "Route /${pfad}"; else schlecht "Route /${pfad} antwortet ${code}"; fi
done
if jq -e '[.. | strings | select(test("48"))] | length > 0' "${RUN}/modul-spulen.json" > /dev/null; then
  ok "Spule #48 in /spulen"
else
  schlecht "Spule #48 fehlt in /spulen"
fi

exit "${fehler}"
