package secrets

import "testing"

func TestEnvName(t *testing.T) {
	t.Parallel()
	if got := EnvName("db-password"); got != "DB_PASSWORD" {
		t.Fatalf("got %q", got)
	}
	if got := EnvName("1secret"); got != "S_1SECRET" {
		t.Fatalf("got %q", got)
	}
}
