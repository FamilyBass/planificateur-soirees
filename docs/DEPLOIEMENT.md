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

### 2.2 Installation en une commande
`update.sh` fait tout : il crée l'utilisateur et les dossiers (§2.1), installe le service systemd, demande l'email et le mot de passe de l'admin pour créer `/etc/family-planning/env`, puis télécharge, vérifie (SHA-256) et démarre le binaire. La sauvegarde est ignorée tant que la base n'existe pas.
```bash
curl -fsSL https://raw.githubusercontent.com/<org>/<repo>/main/deploy/update.sh -o /tmp/update.sh
sudo GITHUB_REPO=<org>/<repo> bash /tmp/update.sh v0.1.1     # remplace par le tag voulu
systemctl status family-planning
curl -I http://127.0.0.1:8080/                                # doit répondre 200
```
Le dépôt doit être **public** pour que le téléchargement fonctionne sans jeton. Pour un dépôt privé, télécharge l'artefact depuis ton PC et copie-le avec `scp`.

### 2.3 Configuration (secrets) : référence
`/etc/family-planning/env` est créé par `update.sh` à la première installation et jamais écrasé ensuite. Pour le créer ou le modifier à la main :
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
- **Téléchargeur de playlists (dépôt `playlist-downloader`)** : il réutilise la connexion de Family Planning. Ajoute `FAMILY_PLANNING_COOKIE_DOMAIN=.familybass.com` (le domaine commun aux deux applications) pour que le cookie de session soit aussi envoyé à `dl.familybass.com`, puis redémarre le service. Les utilisateurs devront se reconnecter une fois. Sans cette variable, le cookie reste limité à l'hôte du planning et le téléchargeur ne voit personne de connecté.

À ce stade l'application répond sur le Pi, uniquement en local. Passe au §6 et §7 avant toute ouverture vers l'extérieur.

---

## 3. Mise à jour

```bash
sudo /opt/family-planning/deploy/update.sh            # dernière Release
sudo /opt/family-planning/deploy/update.sh v1.2.0     # version précise (aussi pour revenir en arrière)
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

Choisis **une** option. Dans tous les cas, l'application est servie en **HTTPS** et son port 8080 reste fermé (elle n'écoute que sur `127.0.0.1`).

### 7.1 Comparatif

| | **A. Gratuit : Caddy + DuckDNS** | **B. Payant : Cloudflare Tunnel** |
|---|---|---|
| Coût | **0 €** (sous-domaine `xxx.duckdns.org`, certificat Let's Encrypt gratuit) | Service gratuit, mais **nom de domaine à acheter** (environ 5 à 15 € par an selon l'extension) |
| Port ouvert sur la box | **80 et 443** | **Aucun** |
| IP de la maison visible | Oui | Non |
| Protection anti-bots / DDoS | Non | Oui (côté Cloudflare) |
| Limitation des tentatives de connexion | Non (à ajouter dans l'app) | Possible (règle *rate limiting* Cloudflare) |
| Fonctionne derrière CGNAT | **Non** | **Oui** |
| Compatible avec le Pi en Wi-Fi invité | Probablement non (voir 7.2) | **Oui** |
| Mise en place | Moyenne (redirection de ports, DuckDNS, Caddy) | Simple (une commande `cloudflared`, rien sur la box) |
| Dépendance à un tiers | DuckDNS (service gratuit, sans garantie) | Cloudflare (trafic transitant par leurs serveurs) |

**Recommandations**
- **Budget zéro et box compatible :** option A, en suivant strictement la checklist de fin de section.
- **Tu peux payer un domaine ou ta box est en CGNAT :** option B. C'est la plus sûre et la plus simple, et la seule qui marche si l'IP est partagée.
- **Application utilisée seulement par quelques personnes de confiance :** Tailscale (VPN gratuit, aucun port ouvert, chaque personne installe l'app) est une troisième voie, la plus fermée mais la moins pratique pour des bénévoles.

### 7.2 Cas particulier : Livebox 6 (Orange / Sosh)
Informations issues de témoignages de la communauté Orange/Sosh, pas de la documentation officielle : **vérifie-les sur ta box**.

- **CGNAT.** Certaines lignes Orange/Sosh sont passées en IPv4 partagée (CGNAT), ce qui bloque toute redirection de ports. Test : compare l'adresse IP WAN affichée dans l'interface de la Livebox (`http://livebox/`, *Informations système*) avec celle que renvoie `curl ifconfig.me` depuis le Pi. **Si elles diffèrent, ou si l'adresse WAN commence par `100.64` à `100.127`, tu es en CGNAT** : l'option A est impossible sans demander au support une IP publique (« IPv4 full stack »). Choisis alors l'option B.
- **Réseau invité.** Il existe uniquement en **Wi-Fi** (pas sur les prises Ethernet : un port RJ45 donne toujours accès au réseau principal). Il est isolé du réseau principal. Les VLAN ne sont pas proposés.
- **Redirection de ports vers le réseau invité.** Ce n'est pas l'usage prévu et je n'ai pas trouvé de confirmation que cela fonctionne. Teste : active le Wi-Fi invité, connecte-y le Pi, réserve-lui une IP fixe (*Baux DHCP statiques*) puis essaie de créer la règle dans *Paramètres avancés → Réseau → NAT/PAT*. Si le Pi n'apparaît pas dans la liste des appareils, c'est impossible.
- **Si tu veux isoler le Pi ET rediriger des ports :** ajoute un petit routeur (environ 20 à 30 €) branché sur la Livebox. Redirige 80/443 de la Livebox vers l'IP du routeur, puis du routeur vers le Pi. Le Pi vit dans le réseau du routeur, séparé du reste de tes appareils (double NAT : c'est normal).
- **Avec l'option B**, rien de tout cela n'est nécessaire : le Pi peut rester en Wi-Fi invité.

Dans tous les cas, désactive l'administration à distance de la Livebox et garde un mot de passe d'admin fort.

---

### 7.3 Option A : Caddy + DuckDNS (gratuit)

**1. Sous-domaine DuckDNS**
1. Connecte-toi sur https://www.duckdns.org (compte Google, GitHub, etc.) et crée un sous-domaine, par exemple `monasso.duckdns.org`. Note ton **token**.
2. Garde le token dans un fichier lisible par root seulement, puis crée le script de mise à jour de l'IP (ton IP publique change) :
   ```bash
   sudo install -m 600 /dev/null /etc/duckdns.conf
   sudo tee /etc/duckdns.conf >/dev/null <<'EOT'
   DUCKDNS_DOMAIN=monasso
   DUCKDNS_TOKEN=colle-ton-token-ici
   EOT
   sudo tee /usr/local/bin/duckdns-update >/dev/null <<'EOT'
   #!/usr/bin/env bash
   . /etc/duckdns.conf
   curl -fsS "https://www.duckdns.org/update?domains=${DUCKDNS_DOMAIN}&token=${DUCKDNS_TOKEN}&ip=" 
   echo
   EOT
   sudo chmod 755 /usr/local/bin/duckdns-update
   echo '*/5 * * * * root /usr/local/bin/duckdns-update >> /var/log/duckdns.log 2>&1' | sudo tee /etc/cron.d/duckdns
   sudo /usr/local/bin/duckdns-update      # doit afficher : OK
   ```
   `ip=` vide : DuckDNS prend l'adresse IP d'où vient la requête. Vérifie avec `nslookup monasso.duckdns.org`.

**2. Caddy** (certificat HTTPS Let's Encrypt automatique, validation HTTP-01 sur le port 80, aucun plugin nécessaire) :
```bash
sudo apt install -y caddy
sudo tee /etc/caddy/Caddyfile >/dev/null <<'EOT'
monasso.duckdns.org {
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

**3. Application** : dans `/etc/family-planning/env`, mets `FAMILY_PLANNING_SECURE_COOKIES=true` puis `sudo systemctl restart family-planning`.

**4. Pare-feu local** : `sudo ufw allow 80/tcp && sudo ufw allow 443/tcp` (voir §6.2).

**5. Box** : redirige uniquement TCP **80** et TCP **443** vers l'IP fixe du Pi (ou du routeur intermédiaire, voir 7.2). Rien d'autre : ni 22, ni 8080. **Pas de DMZ, pas d'UPnP.**

**6. Test** depuis l'extérieur (4G, Wi-Fi coupé) : `https://monasso.duckdns.org` doit s'ouvrir avec le cadenas, et `http://` doit rediriger vers `https://`. Si le certificat n'est pas délivré : `journalctl -u caddy -n 50`.

### 7.4 Option B : Cloudflare Tunnel (domaine payant, rien à ouvrir)
1. **Acheter un nom de domaine** (Cloudflare Registrar le vend au prix coûtant, d'autres registrars conviennent) et le rattacher à un compte Cloudflare gratuit (offre *Free*). Un sous-domaine DuckDNS ne convient pas : Cloudflare doit gérer le DNS du domaine.
2. Dans *Zero Trust → Networks → Tunnels*, crée un tunnel et exécute sur le Pi la commande d'installation de `cloudflared` (Linux, ARM64) affichée sur la page. Il se lance comme un service systemd.
3. Ajoute un *Public Hostname* : `planning.exemple.fr` → type `HTTP` → URL `localhost:8080`.
4. Dans `/etc/family-planning/env` : `FAMILY_PLANNING_SECURE_COOKIES=true`, puis `sudo systemctl restart family-planning`.
5. Ufw : n'ouvre **rien** en entrée (le tunnel est une connexion sortante). Si tu avais ouvert 80/443, retire-les : `sudo ufw delete allow 80/tcp` et `sudo ufw delete allow 443/tcp`.
6. Dans Cloudflare : *SSL/TLS → Full*, *Always Use HTTPS*, et une règle de **rate limiting** sur `/api/*` (*Security → WAF*), car l'application ne limite pas elle-même les tentatives de connexion. Vérifie sur le site de Cloudflare les limites actuelles de l'offre gratuite.
7. Sur la Livebox : aucune règle NAT/PAT à créer.

### 7.5 Checklist avant d'ouvrir
- [ ] SSH par clé uniquement, port 22 non redirigé
- [ ] `ufw` actif, 8080 fermé
- [ ] `FAMILY_PLANNING_ADDR=127.0.0.1:8080` et `FAMILY_PLANNING_SECURE_COOKIES=true`
- [ ] Mot de passe admin long, unique, différent de tout autre
- [ ] `unattended-upgrades` et `fail2ban` actifs
- [ ] Sauvegarde automatique **et** copie hors carte SD
- [ ] Ni DMZ ni UPnP sur la box, administration à distance de la box désactivée
- [ ] Test de ports depuis l'extérieur : seuls 80 et 443 (option A) ou rien (option B) répondent
- [ ] Si possible, Pi isolé du reste du réseau (réseau invité, ou routeur dédié)

### 7.6 Réduire l'exposition
Si l'application ne sert qu'autour des soirées, tu peux l'éteindre le reste du temps (`sudo systemctl stop caddy` ou `sudo systemctl stop cloudflared`).

---

## 8. Dépannage

| Symptôme | Commande / piste |
|---|---|
| Le service ne démarre pas | `journalctl -u family-planning -n 100 --no-pager` |
| Pas d'admin créé | Vérifie `ADMIN_EMAIL` / `ADMIN_PASSWORD` dans `/etc/family-planning/env` (créé seulement s'il n'y a aucun admin) |
| `permission denied` sur la base | `sudo chown -R family-planning:family-planning /var/lib/family-planning` |
| Impossible de se connecter en HTTPS-only | `SECURE_COOKIES=true` exige un accès réel en HTTPS (pas `http://IP:8080`) |
| Certificat Caddy non délivré | Ports 80/443 bien redirigés ? CGNAT (voir 7.2) ? `journalctl -u caddy -n 50` ; `nslookup` du domaine = IP publique ? |
| `update.sh` : empreinte invalide | Téléchargement corrompu ou Release incomplète ; ne rien installer, relancer plus tard |
| Carte SD lente / erreurs I/O | Alimentation insuffisante ou carte usée : changer de carte et restaurer (§5) |
