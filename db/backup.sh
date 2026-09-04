#!/bin/sh
# Security checklist item: "regular backups: a nightly pg_dump of the
# Postgres volume." Runs as its own long-lived container (see the
# "backup" service in docker-compose.yml): dumps immediately on start,
# then every 24h, keeping the last RETENTION_DAYS worth of dumps.
set -eu

RETENTION_DAYS="${RETENTION_DAYS:-14}"
BACKUP_DIR="/backups"
HOST="postgres"
DB="ai_monitor"
USER="postgres"

run_backup() {
    timestamp=$(date +%Y%m%d-%H%M%S)
    dest="${BACKUP_DIR}/ai_monitor-${timestamp}.sql.gz"
    echo "[backup] starting dump to ${dest}"
    if pg_dump -h "$HOST" -U "$USER" "$DB" | gzip > "${dest}.tmp"; then
        mv "${dest}.tmp" "$dest"
        echo "[backup] completed: ${dest}"
    else
        echo "[backup] pg_dump failed, removing partial file" >&2
        rm -f "${dest}.tmp"
    fi

    echo "[backup] pruning dumps older than ${RETENTION_DAYS} days"
    find "$BACKUP_DIR" -name 'ai_monitor-*.sql.gz' -mtime "+${RETENTION_DAYS}" -delete
}

while true; do
    run_backup
    sleep 86400
done
