# Family Planning

Planning des bénévoles d'un soundsystem. Un seul binaire Go statique (SQLite pur Go + frontend React embarqué), conçu pour un Raspberry Pi 3.

## Build rapide (copier-coller, PowerShell, depuis la racine)
```powershell
cd frontend; npm ci; npm run build; cd ..; go build -o family-planning.exe ./cmd/family-planning; .\family-planning.exe
```
Copie d'abord `.env.exemple` en `.env` et renseigne l'email et le mot de passe admin. Ouvre ensuite http://localhost:8080.

## Développement
```bash
cd frontend && npm ci && npm run build   # génère frontend/dist (embarqué via go:embed)
go vet ./... && go test ./...
FAMILY_PLANNING_ADMIN_EMAIL=admin@example.com FAMILY_PLANNING_ADMIN_PASSWORD=changeme123 go run ./cmd/family-planning
# front en live : cd frontend && npm run dev  (proxy /api -> :8080)
```

## Variables d'environnement
Un fichier `.env` (voir `.env.exemple`) est lu au démarrage depuis le dossier courant (ou `FAMILY_PLANNING_ENV_FILE`) ; l'environnement réel reste prioritaire.

`FAMILY_PLANNING_ADDR` (`:8080`), `FAMILY_PLANNING_DB`, `FAMILY_PLANNING_SESSION_SECRET`, `FAMILY_PLANNING_SECURE_COOKIES` (`true` derrière HTTPS), `FAMILY_PLANNING_ADMIN_EMAIL`, `FAMILY_PLANNING_ADMIN_PASSWORD`, `FAMILY_PLANNING_ADMIN_PSEUDO`.

## Build Raspberry Pi
`CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./cmd/family-planning` (ou `GOARCH=arm GOARM=7`). La CI publie les binaires + `.sha256`.

## Déploiement
Sur le Pi, une seule commande installe ou met à jour (création de l'utilisateur, des dossiers, du service et du fichier d'environnement incluse à la première installation) :
`sudo /opt/family-planning/deploy/update.sh v0.1.1` (sans tag : dernière release).
Première installation, sur un Pi vierge : `curl -fsSL https://raw.githubusercontent.com/FamilyBass/planificateur-soirees/main/deploy/update.sh -o /tmp/update.sh && sudo bash /tmp/update.sh v0.1.1`.
`deploy/backup.sh` conserve strictement les 2 dernières sauvegardes ; la sauvegarde est ignorée tant que la base n'existe pas.

Guide complet (OS, installation, mise à jour, sauvegarde/restauration, pare-feu, exposition Internet) : [docs/DEPLOIEMENT.md](docs/DEPLOIEMENT.md).
