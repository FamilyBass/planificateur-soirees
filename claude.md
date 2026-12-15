# Family Planning — Gestion de planning bénévoles soundsystem

Application web légère permettant à une association soundsystem d'organiser et de répartir les créneaux des bénévoles lors des soirées.

## 1. Cible matérielle & contraintes d'architecture
- **Matériel cible :** Raspberry Pi 3 (1 Go de RAM, stockage sur carte microSD).
- **Livrable unique :** un seul exécutable Go compilé de manière statique (`CGO_ENABLED=0`) pour Linux ARM (`arm64` / `arm` selon l'OS du Pi), embarquant le frontend compilé via `//go:embed`.
- **Zéro service lourd :** pas de Docker multi-conteneurs ni de serveur de base de données externe en RAM. Tout tourne dans le binaire Go géré par un service `systemd`.
- **Base de données :** SQLite en fichier local via un driver pur Go (`modernc.org/sqlite`), avec mode `WAL` activé (`PRAGMA journal_mode=WAL;`) et clés étrangères activées (`PRAGMA foreign_keys=ON;`).

## 2. Stack technique imposée
- **Backend :** Go (bibliothèque standard `net/http` avec routage Go 1.22+, pas de gros framework inutile).
- **Authentification :** sessions sécurisées par cookie `HttpOnly` + mots de passe hachés avec `bcrypt` / `argon2id`.
- **Frontend :** React + TypeScript + Vite (interface légère, mobile-first pour les bénévoles sur téléphone).
  - Build statique généré dans `frontend/dist` et embarqué dans le binaire Go.
  - Fallback SPA côté Go : toute route non-API et non-fichier statique renvoie `index.html`.
- **CI/CD & Déploiement :**
  - Pipeline GitHub Actions qui build le front (`npm ci && npm run build`), compile le binaire Go pour Raspberry Pi 3 et le publie en Release / artefact avec son empreinte SHA-256.
  - Script Bash de déploiement sur le Pi (`deploy/update.sh`) qui télécharge l'artefact, vérifie le hash, sauvegarde la base SQLite, remplace le binaire et redémarre le service `systemd`.
- **Sauvegardes (rotation stricte à 2 maximum) :**
  - Avant chaque mise à jour ou via tâche planifiée, export sain de SQLite via `.backup` (pas de simple `cp` à chaud) dans une archive `.tar.gz`.
  - Conserver **uniquement les 2 dernières archives** sur la carte SD et supprimer automatiquement les plus anciennes.

## 3. Périmètre fonctionnel, rôles & cycle de vie des comptes
- **Demande et validation d'inscription :**
  - N'importe quel utilisateur peut soumettre une demande de création de compte (`status = 'pending'`).
  - Un compte `pending` ne peut pas encore accéder aux plannings tant qu'un `admin` n'a pas approuvé sa demande (et choisi son rôle : `viewer` ou `volunteer`).
  - Premier administrateur initialisé automatiquement au démarrage via variables d'environnement (`FAMILY_PLANNING_ADMIN_EMAIL`, `FAMILY_PLANNING_ADMIN_PASSWORD`) s'il n'existe aucun `admin` en base.
- **Profils & permissions (`role`) :**
  - `viewer` : accès en **lecture seule** aux soirées publiées, aux postes et aux plannings (ne peut ni modifier les plannings, ni s'inscrire/désinscrire sur des créneaux).
  - `volunteer` (bénévole) : consulte les soirées publiées, s'inscrit / se désinscrit sur les créneaux disponibles (dans la limite de capacité max et sans chevauchement horaire), et voit son planning personnel.
  - `admin` (organisateur) : tous les droits, dont :
    - Créer, modifier et supprimer les soirées, postes et créneaux ; affecter ou retirer manuellement n'importe quel bénévole sur un créneau.
    - Consulter les demandes de création de compte (`pending`), les accepter (en attribuant le rôle `viewer`, `volunteer` ou `admin`) ou les refuser.
    - Changer le rôle d'un utilisateur existant.
    - **Supprimer des profils** (suppression unitaire ou nettoyage en lot des comptes `volunteer` / `viewer` une fois les soirées terminées, avec suppression en cascade des inscriptions associées et protection empêchant un admin de supprimer le dernier compte `admin` actif).
- **Modèle de données :**
  - `users` (id, pseudo, email, phone, password_hash, role `['viewer', 'volunteer', 'admin']`, status `['pending', 'active']`, created_at)
  - `events` (id, title, date_start, date_end, location, description, is_published)
  - `posts` (id, event_id, name — ex. Bar, Caisse, Accueil, Montage, Démontage, Régie/Son, Sécurité —, description)
  - `shifts` (id, post_id, start_time, end_time, max_volunteers)
  - `assignments` (id, shift_id, user_id, created_at — `ON DELETE CASCADE` sur `user_id` et `shift_id`, contrainte d'unicité `(shift_id, user_id)` et vérification de non-chevauchement horaire pour un même utilisateur)
- **Application sœur : téléchargeur de playlists (dépôt séparé `playlist-downloader`)** : il délègue son authentification à Family Planning, qui reste la seule source des comptes.
  - Cookie de session partageable : `FAMILY_PLANNING_COOKIE_DOMAIN` (ex. `.familybass.com`) ; vide = cookie limité à l'hôte. La déconnexion efface les deux variantes.
  - **Contrat** : `GET /api/auth/me` renvoie au moins `{id, pseudo, role, status}` (`401` si non connecté). Ces champs ne sont **jamais renommés ni supprimés** ; seuls des ajouts sont permis (test `TestMeContractForDownloader`). Toute rupture passe par un nouvel endpoint maintenu en parallèle.
  - Accès au téléchargeur : rôles `volunteer` et `admin` (choix fait côté téléchargeur). Pas de rôle dédié pour l'instant ; si on en ajoute un, la contrainte `CHECK` sur `role` impose de reconstruire `users` **avec les clés étrangères désactivées hors transaction** (sinon `ON DELETE CASCADE` vide `assignments`, `sessions` et préférences).
  - Retour après connexion : `?next=<url>` sur la page de connexion, accepté uniquement pour le domaine du site et ses sous-domaines (`frontend/src/next.ts`, pas de redirection ouverte).

## 4. Structure de dossiers attendue
```text
family-planning/
├── cmd/family-planning/main.go # Point d'entrée, flags/env, bootstrap admin, serveur HTTP, embed front
├── internal/
│   ├── config/                 # Configuration (port, chemin DB, secret session, admin initial)
│   ├── database/               # Connexion SQLite, migrations SQL embarquées, backup
│   ├── auth/                   # Hash mots de passe, middleware rôles/statut actif, sessions
│   ├── handlers/               # Endpoints REST JSON (/api/...) + endpoints admin comptes
│   └── models/                 # Structs et requêtes SQL
├── frontend/                   # Projet React + Vite + TypeScript
├── deploy/
│   ├── family-planning.service # Unité systemd pour le Raspberry Pi 3
│   ├── backup.sh               # Backup SQLite + rotation max 2 fichiers
│   └── update.sh               # Téléchargement artefact CI + backup + restart
├── .github/workflows/build.yml # Pipeline CI build front + cross-compile Go ARM
├── CLAUDE.md
└── go.mod
```

## 5. Workflow Git
- Faire un **commit Git local** (`git add` + `git commit`, en **Conventional Commits** : `feat:`, `fix:`, `test:`, `ci:`, `docs:`, `chore:`…) dès qu'un bloc majeur est terminé et que ses tests/builds passent.
- **Ne jamais faire de `git push`** (aucun envoi vers un dépôt distant sans demande explicite de l'utilisateur).
