-- Poste « sur sélection » (ex. Régie/Son, Lights) : la génération automatique
-- ne l'attribue qu'aux bénévoles qui l'ont explicitement choisi.
ALTER TABLE posts ADD COLUMN restricted INTEGER NOT NULL DEFAULT 0;
