# Déploiement sur Raspberry Pi 3

Guide complet : matériel, installation, mise à jour, sauvegarde/restauration et exposition sécurisée sur Internet.

## Sommaire
1. [Matériel et système](#1-matériel-et-système)
2. [Installation de l'application](#2-installation-de-lapplication)
3. [Mise à jour](#3-mise-à-jour)
4. [Sauvegarde](#4-sauvegarde)
5. [Restauration](#5-restauration)
6. [Sécuriser le Pi](#6-sécuriser-le-pi)
7. [Exposer l'application sur Internet](#7-exposer-lapplication-sur-internet)
8. [Dépannage](#8-dépannage)

---

## 1. Matériel et système

| Élément | Recommandation |
|---|---|
| Carte | Raspberry Pi 3 (B ou B+), 1 Go de RAM |
| Stockage | Carte microSD **16 Go minimum, classe A1/A2, marque connue** (SanDisk, Samsung). Les cartes bon marché meurent vite. |
| Alimentation | Officielle 5 V / 2,5 A. Une alim faible provoque corruptions et redémarrages. |
| Réseau | Câble Ethernet de préférence (plus fiable que le Wi-Fi) |
| Option | Clé USB ou second support pour les copies de sauvegarde (voir §4) |

**Système : Raspberry Pi OS Lite 64-bit** (Debian *Bookworm* ou plus récent, sans bureau).
Le Pi 3 est un processeur 64 bits, donc le binaire `arm64` convient. Sans interface graphique, le système consomme moins de RAM et expose moins de services. Si tu pars sur une image 32 bits, le script `update.sh` détecte l'architecture et prend le binaire `arm`.

### Préparer la carte SD
1. Installe **Raspberry Pi Imager** sur ton PC (https://www.raspberrypi.com/software/).
2. *Choose Device* : Raspberry Pi 3. *Choose OS* : **Raspberry Pi OS (other) → Raspberry Pi OS Lite (64-bit)**.
3. Clique sur l'engrenage / *Modifier les réglages* avant d'écrire :
   - nom d'hôte : `family-planning`
   - utilisateur + **mot de passe fort** (n'utilise pas `pi` / `raspberry`)
   - Wi-Fi si besoin, fuseau horaire `Europe/Paris`, clavier `fr`
   - onglet *Services* : **activer SSH**, authentification **par clé publique** (colle ta clé `~/.ssh/id_ed25519.pub`)
4. Écris la carte, insère-la dans le Pi, branche Ethernet puis l'alimentation.
5. Connecte-toi : `ssh <utilisateur>@family-planning.local`

### Réglages de base
```bash
sudo apt update && sudo apt full-upgrade -y
sudo apt install -y sqlite3 curl ufw unattended-upgrades
sudo timedatectl set-timezone Europe/Paris
sudo dpkg-reconfigure -plow unattended-upgrades   # mises à jour de sécurité automatiques
```
Dans ta box, **réserve une IP fixe** au Pi (bail DHCP statique sur son adresse MAC). Indispensable pour la redirection de ports du §7.

---

## 2. Installation de l'application

Le binaire est compilé par la CI GitHub (`.github/workflows/build.yml`) et publié en Release avec son `.sha256`. Il faut donc avoir poussé un tag `vX.Y.Z` pour qu'une Release existe.

### 2.1 Utilisateur et dossiers
```bash
sudo useradd --system --home /var/lib/family-planning --shell /usr/sbin/nologin family-planning
sudo install -d -o family-planning -g family-planning -m 750 /var/lib/family-planning /var/backups/family-planning
sudo install -d -m 755 /opt/family-planning
sudo install -d -m 750 -g family-planning /etc/family-planning
```

### 2.2 Récupérer les scripts de déploiement
```bash
git clone https://github.com/<org>/<repo>.git ~/planificateur-soirees   # ou copie seulement le dossier deploy/
sudo install -m 755 ~/planificateur-soirees/deploy/backup.sh ~/planificateur-soirees/deploy/update.sh /opt/family-planning/
sudo cp ~/planificateur-soirees/deploy/family-planning.service /etc/systemd/system/
```

### 2.3 Configuration (secrets)
```bash
SECRET=$(openssl rand -hex 32)
sudo tee /etc/family-planning/env >/dev/null <<EOT
FAMILY_PLANNING_ADMIN_EMAIL=admin@exemple.fr
FAMILY_PLANNING_ADMIN_PASSWORD=<un mot de passe long et unique>
FAMILY_PLANNING_ADMIN_PSEUDO=admin
FAMILY_PLANNING_SESSION_SECRET=$SECRET
# Écoute locale uniquement : c'est le reverse proxy (§7) qui est exposé.
FAMILY_PLANNING_ADDR=127.0.0.1:8080
# Passer à true dès que l'accès se fait en HTTPS (§7).
FAMILY_PLANNING_SECURE_COOKIES=false
EOT
sudo chown root:family-planning /etc/family-planning/env && sudo chmod 640 /etc/family-planning/env
```
- Le compte admin n'est créé qu'**au premier démarrage, s'il n'existe aucun admin** en base. Une fois connecté, change ce mot de passe depuis l'application puis tu peux retirer `FAMILY_PLANNING_ADMIN_PASSWORD` du fichier.
- Les valeurs de ce fichier remplacent celles du service (`FAMILY_PLANNING_ADDR=:8080`), c'est voulu.

### 2.4 Premier lancement
```bash
export GITHUB_REPO=<org>/<repo>
sudo -E /opt/family-planning/update.sh v1.0.0      # télécharge, vérifie le SHA-256, installe
sudo systemctl daemon-reload
sudo systemctl enable --now family-planning
systemctl status family-planning
curl -I http://127.0.0.1:8080/                      # doit répondre 200
```
> `update.sh` échoue à la sauvegarde tant que la base n'existe pas (premier lancement). Dans ce cas, installe le binaire à la main :
> `curl -fLO https://github.com/<org>/<repo>/releases/download/v1.0.0/family-planning-linux-arm64{,.sha256}`, vérifie avec `sha256sum -c family-planning-linux-arm64.sha256`, puis `sudo install -m 755 family-planning-linux-arm64 /opt/family-planning/family-planning`.

> Le dépôt doit être **public** pour que `update.sh` puisse télécharger sans jeton. Pour un dépôt privé, télécharge l'artefact depuis ton PC et copie-le avec `scp`.

À ce stade l'application répond sur le Pi, uniquement en local. Passe au §6 et §7 avant toute ouverture vers l'extérieur.

---

## 3. Mise à jour

```bash
export GITHUB_REPO=<org>/<repo>
sudo -E /opt/family-planning/update.sh            # dernière Release
sudo -E /opt/family-planning/update.sh v1.2.0     # version précise (aussi pour revenir en arrière)
```
Le script :
1. télécharge le binaire adapté (`arm64` ou `arm`) et son `.sha256` ;
2. **refuse de continuer si l'empreinte ne correspond pas** ;
3. fait une sauvegarde de la base (`backup.sh`) ;
4. remplace le binaire de façon atomique et redémarre le service ;
5. si le service ne repart pas, **remet automatiquement l'ancien binaire**.

Les migrations SQL sont embarquées et appliquées au démarrage. Après une mise à jour : `journalctl -u family-planning -n 50 --no-pager`.

**Retour arrière manuel** (si un bug apparaît après coup) : relance `update.sh` avec le tag précédent. Si une migration a modifié le schéma et que l'ancienne version ne le comprend pas, restaure aussi la sauvegarde faite juste avant la mise à jour (§5).

---

## 4. Sauvegarde

`deploy/backup.sh` utilise `sqlite3 .backup` (copie cohérente à chaud, jamais un simple `cp`), vérifie `PRAGMA integrity_check`, produit `family-planning-AAAAMMJJ-HHMMSS.tar.gz` dans `/var/backups/family-planning/` et **ne garde que les 2 plus récentes**.

### Manuelle
```bash
sudo -u family-planning /opt/family-planning/backup.sh
```

### Automatique (tous les jours à 4 h)
```bash
echo '0 4 * * * family-planning /opt/family-planning/backup.sh >> /var/log/family-planning-backup.log 2>&1' | sudo tee /etc/cron.d/family-planning-backup
sudo touch /var/log/family-planning-backup.log && sudo chown family-planning /var/log/family-planning-backup.log
```
`update.sh` fait aussi une sauvegarde avant chaque mise à jour. Avec la rotation à 2, un `update.sh` lancé deux fois d'affilée écrase les sauvegardes plus anciennes : vérifie que le service fonctionne avant de relancer une mise à jour.

### ⚠️ Copie hors de la carte SD
Les 2 sauvegardes sont **sur la même carte SD** que la base : si la carte meurt, tout disparaît. Récupère régulièrement une archive ailleurs (depuis ton PC, par exemple) :
```bash
scp <utilisateur>@family-planning.local:/var/backups/family-planning/family-planning-*.tar.gz ./sauvegardes/
```
Les archives contiennent les emails, téléphones et hash de mots de passe des bénévoles : stocke-les de façon privée (RGPD).

---

## 5. Restauration

```bash
# 1. Choisir l'archive
ls -lt /var/backups/family-planning/

# 2. Arrêter le service
sudo systemctl stop family-planning

# 3. Garder l'état actuel au cas où
sudo mv /var/lib/family-planning/family-planning.db /var/lib/family-planning/family-planning.db.avant-restauration
sudo rm -f /var/lib/family-planning/family-planning.db-wal /var/lib/family-planning/family-planning.db-shm

# 4. Extraire l'archive choisie à la place de la base
sudo tar -xzf /var/backups/family-planning/family-planning-AAAAMMJJ-HHMMSS.tar.gz -C /var/lib/family-planning
sudo chown family-planning:family-planning /var/lib/family-planning/family-planning.db
sudo chmod 640 /var/lib/family-planning/family-planning.db

# 5. Vérifier puis redémarrer
sudo -u family-planning sqlite3 /var/lib/family-planning/family-planning.db 'PRAGMA integrity_check;'   # doit afficher : ok
sudo systemctl start family-planning
systemctl status family-planning
```
Supprime `family-planning.db.avant-restauration` une fois la restauration confirmée.

### Reconstruire un Pi entier (carte SD morte)
1. Refais §1 et §2 (jusqu'à la création des dossiers et du fichier `env`, sans démarrer le service).
2. Copie une archive sur le Pi dans `/var/backups/family-planning/`.
3. Installe le binaire (§2.4), applique la procédure de restauration ci-dessus, puis démarre le service.

### Tester ses sauvegardes
Une sauvegarde jamais restaurée n'est pas une sauvegarde. Une fois par trimestre, extrais une archive dans `/tmp` et lance `sqlite3 family-planning.db 'SELECT count(*) FROM users;'`.

---

## 6. Sécuriser le Pi

À faire **avant** d'ouvrir quoi que ce soit vers Internet.

### 6.1 SSH : clés uniquement
```bash
sudo tee /etc/ssh/sshd_config.d/99-durcissement.conf >/dev/null <<'EOT'
PasswordAuthentication no
PermitRootLogin no
KbdInteractiveAuthentication no
EOT
sudo systemctl restart ssh
```
Teste la connexion par clé dans un **second terminal** avant de fermer le premier. **Ne jamais rediriger le port 22 sur la box.**

### 6.2 Pare-feu local (ufw)
Remplace `192.168.1.0/24` par le réseau de ta box.
```bash
sudo ufw default deny incoming
sudo ufw default allow outgoing
sudo ufw allow from 192.168.1.0/24 to any port 22 proto tcp   # SSH depuis le réseau local seulement
sudo ufw allow 80/tcp                                          # uniquement si option A du §7
sudo ufw allow 443/tcp                                         # uniquement si option A du §7
sudo ufw enable
sudo ufw status verbose
```
Le port 8080 de l'application n'est **jamais** ouvert : elle n'écoute que sur `127.0.0.1`.

### 6.3 fail2ban (blocage des tentatives répétées sur SSH)
```bash
sudo apt install -y fail2ban
sudo systemctl enable --now fail2ban
```

### 6.4 Autres bonnes pratiques
- Mises à jour de sécurité automatiques (`unattended-upgrades`, déjà configuré au §1) et `sudo apt update && sudo apt full-upgrade` de temps en temps.
- Aucun service inutile : `sudo ss -tlnp` ne doit montrer que SSH, l'app sur 127.0.0.1:8080 et éventuellement Caddy.
- Le service systemd tourne déjà sous un utilisateur dédié sans shell, avec `NoNewPrivileges`, `ProtectSystem=strict` et `ProtectHome`.
- Mots de passe admin longs et uniques. L'application ne propose pas (encore) de limitation du nombre de tentatives de connexion : c'est une raison de plus de passer par Cloudflare (option B) ou d'exposer le moins possible.

---

## 7. Exposer l'application sur Internet

Choisis **une** option. Dans tous les cas, l'application est servie en **HTTPS** et son port 8080 reste fermé.

| | A. Reverse proxy Caddy + redirection de ports | B. Cloudflare Tunnel (recommandé pour la sécurité) |
|---|---|---|
| Port ouvert sur la box | 80 et 443 | **Aucun** |
| IP de la maison visible | Oui | Non |
| Protection anti-bots / DDoS | Non | Oui (côté Cloudflare) |
| Fonctionne derrière CGNAT (4G, certaines box) | Non | Oui |
| Nécessite | Un nom de domaine (ou DuckDNS gratuit) | Un domaine géré chez Cloudflare (gratuit) |

### Option B : Cloudflare Tunnel (aucun port à ouvrir)
1. Ajoute ton domaine à un compte Cloudflare gratuit (changement des serveurs DNS chez ton registrar).
2. Dans *Zero Trust → Networks → Tunnels*, crée un tunnel, puis suis la commande d'installation de `cloudflared` pour Linux ARM64 affichée sur la page.
3. Ajoute un *Public Hostname* : `planning.exemple.fr` → service `HTTP` → `localhost:8080`.
4. Dans `/etc/family-planning/env` : `FAMILY_PLANNING_SECURE_COOKIES=true`, puis `sudo systemctl restart family-planning`.
5. Ufw : **ne rien ouvrir** (retire les règles 80/443 : `sudo ufw delete allow 80/tcp`, idem 443).
6. Dans Cloudflare, active *SSL/TLS → Full* et *Always Use HTTPS*. Option : une règle de limitation de débit sur `/api/*` (Security → WAF → Rate limiting).

### Option A : Caddy + redirection de ports
1. **Nom de domaine.** Soit un domaine à toi, soit un sous-domaine gratuit sur https://www.duckdns.org (installe leur script de mise à jour d'IP en cron : ton IP publique change).
2. **Installer Caddy** (certificat HTTPS Let's Encrypt automatique) :
   ```bash
   sudo apt install -y caddy
   sudo tee /etc/caddy/Caddyfile >/dev/null <<'EOT'
   planning.exemple.fr {
       encode gzip
       reverse_proxy 127.0.0.1:8080
       header {
           Strict-Transport-Security "max-age=31536000"
           X-Content-Type-Options "nosniff"
           Referrer-Policy "same-origin"
       }
   }
   EOT
   sudo systemctl reload caddy
   ```
3. Dans `/etc/family-planning/env` : `FAMILY_PLANNING_SECURE_COOKIES=true`, puis `sudo systemctl restart family-planning`.
4. **Sur la box** (interface d'administration, rubrique *NAT/PAT*, *Redirection de ports* ou *Serveur virtuel*) : redirige uniquement
   - TCP **80** → IP fixe du Pi, port 80 (nécessaire à Let's Encrypt)
   - TCP **443** → IP fixe du Pi, port 443

   Rien d'autre : ni 22, ni 8080. **N'active pas la « DMZ »** ni l'UPnP pour ce Pi.
5. Teste depuis l'extérieur (4G, sans Wi-Fi) : `https://planning.exemple.fr`. Vérifie le cadenas et que `http://` redirige vers `https://`.
6. Contrôle les ports vus d'Internet avec un scanner externe (par exemple https://www.shodan.io/host/<ton-ip> ou `nmap` depuis un autre réseau) : seuls 80 et 443 doivent répondre.

### Checklist avant d'ouvrir
- [ ] SSH par clé uniquement, port 22 non redirigé
- [ ] `ufw` actif, 8080 fermé
- [ ] `FAMILY_PLANNING_ADDR=127.0.0.1:8080` et `FAMILY_PLANNING_SECURE_COOKIES=true`
- [ ] Mot de passe admin fort, différent de tout autre
- [ ] `unattended-upgrades` et `fail2ban` actifs
- [ ] Sauvegarde automatique en place **et** une copie hors carte SD
- [ ] Ni DMZ ni UPnP sur la box

### Réduire l'exposition
Si l'application ne sert qu'aux soirées, tu peux n'exposer le service que pendant les périodes d'inscription (`sudo systemctl stop caddy` / `cloudflared`), ou n'y accéder que par **Tailscale** (VPN gratuit, aucun port ouvert, chaque bénévole installe l'app Tailscale), ce qui est la solution la plus fermée mais la moins pratique pour les bénévoles.

---

## 8. Dépannage

| Symptôme | Commande / piste |
|---|---|
| Le service ne démarre pas | `journalctl -u family-planning -n 100 --no-pager` |
| Pas d'admin créé | Vérifie `ADMIN_EMAIL` / `ADMIN_PASSWORD` dans `/etc/family-planning/env` (créé seulement s'il n'y a aucun admin) |
| `permission denied` sur la base | `sudo chown -R family-planning:family-planning /var/lib/family-planning` |
| Impossible de se connecter en HTTPS-only | `SECURE_COOKIES=true` exige un accès réel en HTTPS (pas `http://IP:8080`) |
| Certificat Caddy non délivré | Ports 80/443 bien redirigés ? `journalctl -u caddy -n 50` ; DNS pointe vers l'IP publique ? |
| `update.sh` : empreinte invalide | Téléchargement corrompu ou Release incomplète ; ne rien installer, relancer plus tard |
| Carte SD lente / erreurs I/O | Alimentation insuffisante ou carte usée : changer de carte et restaurer (§5) |
