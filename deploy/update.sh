#!/usr/bin/env bash
# Met à jour Family Planning sur le Raspberry Pi depuis une Release GitHub :
# téléchargement, vérification SHA-256, sauvegarde, remplacement du binaire, redémarrage.
# Usage : sudo ./update.sh [tag]   (défaut : dernière release)
# Variables : GITHUB_REPO (obligatoire, ex. org/planificateur-soirees), INSTALL_DIR, SERVICE
set -euo pipefail

REPO="${GITHUB_REPO:?Définir GITHUB_REPO (ex. mon-asso/planificateur-soirees)}"
INSTALL_DIR="${INSTALL_DIR:-/opt/family-planning}"
SERVICE="${SERVICE:-family-planning}"
TAG="${1:-latest}"
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

case "$(uname -m)" in
  aarch64|arm64) ARCH=arm64 ;;
  armv7l|armv6l|armhf) ARCH=arm ;;
  *) echo "Architecture non supportée : $(uname -m)" >&2; exit 1 ;;
esac
ASSET="family-planning-linux-$ARCH"

if [ "$TAG" = "latest" ]; then
  BASE="https://github.com/$REPO/releases/latest/download"
else
  BASE="https://github.com/$REPO/releases/download/$TAG"
fi

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
cd "$WORK"

echo "Téléchargement de $ASSET ($TAG)…"
curl -fsSL -o "$ASSET" "$BASE/$ASSET"
curl -fsSL -o "$ASSET.sha256" "$BASE/$ASSET.sha256"

echo "Vérification SHA-256…"
EXPECTED="$(awk '{print $1}' "$ASSET.sha256")"
ACTUAL="$(sha256sum "$ASSET" | awk '{print $1}')"
[ -n "$EXPECTED" ] && [ "$EXPECTED" = "$ACTUAL" ] || { echo "Empreinte invalide (attendu $EXPECTED, obtenu $ACTUAL)" >&2; exit 1; }

echo "Sauvegarde de la base…"
"$HERE/backup.sh"

BIN="$INSTALL_DIR/family-planning"
[ -f "$BIN" ] && cp -p "$BIN" "$WORK/previous"
chmod 755 "$ASSET"
install -m 755 "$ASSET" "$BIN.new"
mv -f "$BIN.new" "$BIN"   # remplacement atomique

echo "Redémarrage du service…"
systemctl restart "$SERVICE"
sleep 3
if ! systemctl is-active --quiet "$SERVICE"; then
  echo "Le service ne démarre pas : retour à la version précédente." >&2
  if [ -f "$WORK/previous" ]; then
    install -m 755 "$WORK/previous" "$BIN"
    systemctl restart "$SERVICE" || true
  fi
  exit 1
fi
echo "Mise à jour terminée."
