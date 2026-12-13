-- Préférences des bénévoles pour une soirée : plages d'indisponibilité
-- et postes souhaités (aucun poste coché = tous les postes conviennent).
CREATE TABLE unavailabilities (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    event_id   INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    start_time TEXT NOT NULL,
    end_time   TEXT NOT NULL,
    CHECK (end_time > start_time)
);
CREATE INDEX idx_unavail_event_user ON unavailabilities(event_id, user_id);

CREATE TABLE post_preferences (
    event_id INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    user_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    post_id  INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    PRIMARY KEY (event_id, user_id, post_id)
);
CREATE INDEX idx_postpref_user ON post_preferences(user_id);
