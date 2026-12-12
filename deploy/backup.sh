#!/usr/bin/env bash
# Sauvegarde saine de la base SQLite (.backup) dans une archive .tar.gz,
# puis rotation stricte : seules les 2 archives les plus récentes sont conservées.
# Prérequis : paquet `sqlite3` (apt install sqlite3).
set -euo pipefail

DB_PATH="${FAMILY_PLANNING_DB:-/var/lib/family-planning/family-planning.db}"
BACKUP_DIR="${BACKUP_DIR:-/var/backups/family-planning}"
KEEP=2

command -v sqlite3 >/dev/null || { echo "sqlite3 introuvable (apt install sqlite3)" >&2; exit 1; }
[ -f "$DB_PATH" ] || { echo "Base introuvable : $DB_PATH" >&2; exit 1; }

mkdir -p "$BACKUP_DIR"
TMP="$(mktemp -d "$BACKUP_DIR/.tmp.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT

STAMP="$(date +%Y%m%d-%H%M%S)"
SNAP="$TMP/family-planning.db"

# Export cohérent à chaud (pas de simple cp).
sqlite3 "$DB_PATH" ".backup '$SNAP'"
[ "$(sqlite3 "$SNAP" 'PRAGMA integrity_check;')" = "ok" ] || { echo "Sauvegarde corrompue" >&2; exit 1; }

ARCHIVE="$BACKUP_DIR/family-planning-$STAMP.tar.gz"
tar -czf "$ARCHIVE" -C "$TMP" family-planning.db
echo "Sauvegarde créée : $ARCHIVE"

# Rotation : ne garder que les $KEEP plus récentes.
ls -1t "$BACKUP_DIR"/family-planning-*.tar.gz 2>/dev/null | tail -n +$((KEEP + 1)) | while IFS= read -r old; do
  rm -f -- "$old"
  echo "Ancienne sauvegarde supprimée : $old"
done
