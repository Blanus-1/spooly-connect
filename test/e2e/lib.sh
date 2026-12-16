# Gemeinsame Helfer für den Ende-zu-Ende-Lauf. Nur in der CI, per "source".
# Erwartet RUN (Arbeitsordner des Servers), CONNECT_ADDR und NS.
URL="http://${CONNECT_ADDR}"
LOG="${RUN}/fakespooly.jsonl"

# Aufruf der API von Connect mit dem Token des Testnutzers.
api() { curl -sS -H "Authorization: Bearer $(cat "${RUN}/token")" "$@"; }

# Alle Drucker, egal wie die Liste verpackt ist.
drucker() {
  api "${URL}/api/v1/devices" |
    jq -c '[.. | objects | select(.kind? == "printer" and .id? != null)] | unique_by(.id)'
}

# Protokoll von Fake-Spooly als eine Liste.
protokoll() { jq -s '.' "${LOG}"; }

# Schlüssel, unter dem sich ein Drucker mit diesem Modell angemeldet hat.
schluessel() {
  protokoll | jq -r --arg m "$1" '[.[] | select(.methode == "POST" and (.pfad | endswith("/lan/prusa-connect/printers")) and .status == 200 and (.body.model | test($m; "i"))) | .body.key] | first // empty'
}

# Hat der Drucker mit diesem Schlüssel einen beendeten Druck mit Messwerten gemeldet?
gemessener_druck() {
  protokoll | jq -e --arg k "$1" '[.[] | select(.methode == "POST" and (.pfad | endswith("/printers/" + $k + "/state")) and .status == 200) | .body.jobs[]? | select(.status == "completed" and any(.gemessen[]?; .quelle == "odometer" or .quelle == "tag"))] | length > 0' > /dev/null
}
