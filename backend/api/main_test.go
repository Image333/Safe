package main

import (
	"errors"
	"os"
	"testing"

	"github.com/golang-migrate/migrate/v4"
)

// fakeMigrator stands in for golang-migrate so the classification of Up() errors can
// be checked without a database connection.
type fakeMigrator struct{ err error }

func (f fakeMigrator) Up() error { return f.err }

// TestRunMigrations_NoChangeIsNotFatal: a restart on an already migrated database
// answers ErrNoChange. Treating it as a failure would kill the pod at every boot,
// which is what the 2026-11-26 incident exposed.
func TestRunMigrations_NoChangeIsNotFatal(t *testing.T) {
	if err := runMigrations(fakeMigrator{err: migrate.ErrNoChange}); err != nil {
		t.Errorf("ErrNoChange ne doit pas être une erreur, obtenu: %v", err)
	}
}

// TestRunMigrations_WrapsRealFailure: a genuine migration error must be returned so
// main exits instead of serving an unmigrated schema.
func TestRunMigrations_WrapsRealFailure(t *testing.T) {
	cause := errors.New("unknown column chat_id")
	err := runMigrations(fakeMigrator{err: cause})
	if err == nil {
		t.Fatal("une erreur de migration doit être remontée")
	}
	if !errors.Is(err, cause) {
		t.Errorf("l'erreur d'origine doit rester accessible: %v", err)
	}
}

// TestRunMigrations_Success: applying pending migrations returns nil.
func TestRunMigrations_Success(t *testing.T) {
	if err := runMigrations(fakeMigrator{}); err != nil {
		t.Errorf("erreur inattendue: %v", err)
	}
}

// TestGetEnv_Fallback: the defaults are what the manifests rely on when a variable is
// missing, so an unset key must answer the fallback rather than an empty string.
func TestGetEnv_Fallback(t *testing.T) {
	key := "SAFE_TEST_DB_HOST"

	os.Unsetenv(key)
	if got := getEnv(key, "127.0.0.1"); got != "127.0.0.1" {
		t.Errorf("fallback attendu 127.0.0.1, obtenu %q", got)
	}

	t.Setenv(key, "my-mariadb-service")
	if got := getEnv(key, "127.0.0.1"); got != "my-mariadb-service" {
		t.Errorf("valeur de l'environnement attendue, obtenu %q", got)
	}
}
