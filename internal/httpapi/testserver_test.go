package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/database"
	"git.lunarlabs.dev/Shipyard/shipyard/internal/storage"
)

func newDBTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	dsn := os.Getenv("SHIPYARD_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SHIPYARD_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := database.Migrate(ctx, pool, "../../migrations"); err != nil {
		t.Fatal(err)
	}
	store, err := storage.NewFilesystemStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	return New(pool, store, Options{SecretsKey: base64.StdEncoding.EncodeToString(make([]byte, 32))}), hex.EncodeToString(suffix)
}
