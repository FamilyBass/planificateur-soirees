package database

import (
	"database/sql"
	"strings"
)

// Backup écrit une copie cohérente de la base dans dest (VACUUM INTO).
// dest ne doit pas exister.
func Backup(db *sql.DB, dest string) error {
	_, err := db.Exec(`VACUUM INTO '` + strings.ReplaceAll(dest, `'`, `''`) + `'`)
	return err
}
