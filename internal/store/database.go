package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	tg "turso.tech/database/tursogo"
)

// WithSchema pins foreign-key enforcement and schema checks to the transaction's connection.
// Only schema initialization may create a database or missing objects.
func WithSchema(path string, create bool, work func(*sql.Tx) error) error {
	if strings.TrimSpace(path) == "" || strings.HasPrefix(path, ":") ||
		strings.ContainsAny(path, "?\x00") || strings.Contains(path, "://") || regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*:`).MatchString(strings.TrimPrefix(path, filepath.VolumeName(path))) {
		return errors.New("provide a local database file with -db")
	}
	if !create {
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("open initialized database: %w", err)
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return errors.New("expected an initialized database file")
		}
	}
	connector, err := tg.NewConnector(path)
	if err != nil {
		return fmt.Errorf("create connector: %w", err)
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := enableForeignKeys(ctx, conn); err != nil {
		return err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()
	if err := checkSchema(ctx, tx, create); err != nil {
		return err
	}
	if work != nil {
		if err := work(tx); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

func enableForeignKeys(ctx context.Context, db *sql.Conn) error {
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		return fmt.Errorf("enable foreign keys: %w", err)
	}
	var enabled int
	if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled); err != nil {
		return fmt.Errorf("verify foreign keys: %w", err)
	}
	if enabled != 1 {
		return errors.New("foreign key enforcement unavailable")
	}
	return nil
}

func checkSchema(ctx context.Context, tx *sql.Tx, create bool) error {
	// The bundled schema contains only plain CREATE statements, one per object.
	for statement := range strings.SplitSeq(Schema, ";") {
		statement = strings.TrimSpace(statement)
		if statement == "" {
			continue
		}
		name := strings.Fields(statement)[2]
		var definition string
		err := tx.QueryRowContext(ctx, "SELECT sql FROM sqlite_schema WHERE name = ? COLLATE NOCASE", name).Scan(&definition)
		if errors.Is(err, sql.ErrNoRows) {
			if !create {
				return fmt.Errorf("missing %s, initialize with cmd/schema", name)
			}
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("create %s: %w", name, err)
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect %s: %w", name, err)
		}
		if canonicalSQL(definition) != canonicalSQL(statement) {
			return fmt.Errorf("incompatible definition for %s", name)
		}
	}
	return nil
}

// Turso formats stored definitions on creation. Keep literal contents intact.
func canonicalSQL(statement string) string {
	parts := strings.Split(statement, "'")
	for i := 0; i < len(parts); i += 2 {
		text := strings.Join(strings.Fields(parts[i]), " ")
		parts[i] = strings.NewReplacer("( ", "(", " )", ")").Replace(text)
	}
	return strings.Join(parts, "'")
}
