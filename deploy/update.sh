#!/usr/bin/env bash
# Installe ou met à jour Family Planning sur le Raspberry Pi depuis une Release GitHub :
# téléchargement, vérification SHA-256, sauvegarde, remplacement du binaire, redémarrage.
# Fonctionne aussi pour la toute première installation (crée utilisateur, dossiers,
# service systemd et fichier d'environnement).
#
# Usage : sudo /opt/family-planning/deploy/update.sh [tag]   (défaut : dernière release)
# Variables : GITHUB_REPO, INSTALL_DIR, SERVICE
set -euo pipefail

REPO="${GITHUB_REPO:-FamilyBass/planificateur-soirees}"
INSTALL_DIR="${INSTALL_DIR:-/opt/family-planning}"
SERVICE="${SERVICE:-family-planning}"
APP_USER="family-planning"
DATA_DIR="/var/lib/family-planning"
BACKUP_DIR="/var/backups/family-planning"
ENV_DIR="/etc/family-planning"
ENV_FILE="$ENV_DIR/env"
TAG="${1:-latest}"

[ "$(id -u)" -eq 0 ] || { echo "Lancer avec sudo." >&2; exit 1; }

case "$(uname -m)" in
  aarch64|arm64) ARCH=arm64 ;;
  armv7l|armv6l|armhf) ARCH=arm ;;
  *) echo "Architecture non supportée : $(uname -m)" >&2; exit 1 ;;
esac
ASSET="family-planning-linux-$ARCH"

if [ "$TAG" = "latest" ]; then
  BASE="https://github.com/$REPO/releases/latest/download"
  RAW_REF="main"
else
  BASE="https://github.com/$REPO/releases/download/$TAG"
  RAW_REF="$TAG"
fi
RAW="https://raw.githubusercontent.com/$REPO/$RAW_REF/deploy"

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

# --- Préparation (idempotente : sans effet si déjà fait) ---------------------
command -v sqlite3 >/dev/null || { echo "Installation de sqlite3…"; apt-get install -y sqlite3 >/dev/null; }
id "$APP_USER" >/dev/null 2>&1 || useradd --system --home "$DATA_DIR" --shell /usr/sbin/nologin "$APP_USER"
mkdir -p "$INSTALL_DIR/deploy" "$DATA_DIR" "$BACKUP_DIR" "$ENV_DIR"
chown "$APP_USER": "$DATA_DIR" "$BACKUP_DIR"

# Scripts de déploiement et unité systemd à la version demandée
# (update.sh mis à jour ici ne s'applique qu'au lancement suivant).
for f in backup.sh update.sh; do
  curl -fsSL -o "$f" "$RAW/$f"
  install -m 755 "$f" "$INSTALL_DIR/deploy/$f"
done
curl -fsSL -o "$SERVICE.service" "$RAW/family-planning.service"
if ! cmp -s "$SERVICE.service" "/etc/systemd/system/$SERVICE.service"; then
  install -m 644 "$SERVICE.service" "/etc/systemd/system/$SERVICE.service"
  systemctl daemon-reload
fi

# Fichier d'environnement : créé une seule fois, jamais écrasé.
if [ ! -f "$ENV_FILE" ]; then
  echo "Première installation : création de $ENV_FILE"
  read -r -p "Email de l'administrateur : " ADMIN_EMAIL
  read -r -s -p "Mot de passe de l'administrateur : " ADMIN_PASSWORD; echo
  [ -n "$ADMIN_EMAIL" ] && [ -n "$ADMIN_PASSWORD" ] || { echo "Email et mot de passe requis." >&2; exit 1; }
  umask 077
  cat > "$ENV_FILE" <<EOF
FAMILY_PLANNING_ADMIN_EMAIL=$ADMIN_EMAIL
FAMILY_PLANNING_ADMIN_PASSWORD=$ADMIN_PASSWORD
FAMILY_PLANNING_SESSION_SECRET=$(head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')
FAMILY_PLANNING_ADDR=127.0.0.1:8080
FAMILY_PLANNING_SECURE_COOKIES=false
EOF
  chmod 600 "$ENV_FILE"
fi

# --- Sauvegarde (ignorée tant que la base n'existe pas) ----------------------
DB_PATH="$DATA_DIR/family-planning.db"
if [ -f "$DB_PATH" ]; then
  echo "Sauvegarde de la base…"
  "$INSTALL_DIR/deploy/backup.sh"
else
  echo "Pas encore de base : première installation, sauvegarde ignorée."
fi

# --- Remplacement du binaire et redémarrage ----------------------------------
BIN="$INSTALL_DIR/family-planning"
[ -f "$BIN" ] && cp -p "$BIN" "$WORK/previous"
chmod 755 "$ASSET"
install -m 755 "$ASSET" "$BIN.new"
mv -f "$BIN.new" "$BIN"   # remplacement atomique

echo "Démarrage du service…"
systemctl enable "$SERVICE" >/dev/null 2>&1 || true
systemctl restart "$SERVICE"
sleep 3
if ! systemctl is-active --quiet "$SERVICE"; then
  echo "Le service ne démarre pas (voir : journalctl -u $SERVICE -n 50)." >&2
  if [ -f "$WORK/previous" ]; then
    echo "Retour à la version précédente." >&2
    install -m 755 "$WORK/previous" "$BIN"
    systemctl restart "$SERVICE" || true
  fi
  exit 1
fi
echo "Terminé : $SERVICE est actif ($TAG)."
