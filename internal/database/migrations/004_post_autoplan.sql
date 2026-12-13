-- Réglages de génération automatique par poste : les créneaux sont créés par
-- la génération à partir de ces paramètres.
--   staff             : personnes présentes en même temps (0 = poste non généré)
--   max_shift_minutes : durée max d'un créneau avant de changer de personne (0 = sans limite)
--   cover_start/end   : plage à couvrir (vide = toute la durée de la soirée)
ALTER TABLE posts ADD COLUMN staff INTEGER NOT NULL DEFAULT 0;
ALTER TABLE posts ADD COLUMN max_shift_minutes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE posts ADD COLUMN cover_start TEXT NOT NULL DEFAULT '';
ALTER TABLE posts ADD COLUMN cover_end TEXT NOT NULL DEFAULT '';
