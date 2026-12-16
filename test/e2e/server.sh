#!/usr/bin/env bash
# Startet und stoppt den Server von Prusa Connect im Ordner run/. Nur in der CI.
set -euo pipefail
cd "${RUN}"

case "${1:-}" in
start)
  # Connect reicht dem Modul nur wenige Variablen weiter, LC_* gehört dazu.
  LC_SPOOLY_TEST_URL="${LC_SPOOLY_TEST_URL:-}" nohup ./prusa_connect_amd64 >> server.log 2>&1 &
  echo $! > server.pid
  for _ in $(seq 1 90); do
    curl -fsS "http://${CONNECT_ADDR}/api/v1/health" > /dev/null 2>&1 && exit 0
    sleep 1
  done
  echo "::error::Server kommt nicht hoch"
  tail -n 60 server.log
  exit 1
  ;;
stop)
  pid=$(cat server.pid)
  kill "${pid}" 2> /dev/null || true
  for _ in $(seq 1 30); do
    kill -0 "${pid}" 2> /dev/null || exit 0
    sleep 1
  done
  kill -9 "${pid}" 2> /dev/null || true
  ;;
*)
  echo "usage: $0 start|stop" >&2
  exit 2
  ;;
esac
