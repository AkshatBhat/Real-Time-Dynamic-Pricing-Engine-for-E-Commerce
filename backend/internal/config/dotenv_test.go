package config

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func resetDotEnvState(t *testing.T) {
	t.Helper()
	dotenvLoadOnce = sync.Once{}
	dotenvLoadErr = nil
	dotenvValues = map[string]string{}
	t.Cleanup(func() {
		dotenvLoadOnce = sync.Once{}
		dotenvLoadErr = nil
		dotenvValues = map[string]string{}
	})
}

func TestDotEnvIsReadButNeverWrittenToProcessEnv(t *testing.T) {
	resetDotEnvState(t)
	dir := t.TempDir()
	content := "# comment\nexport DPE_TEST_DOTENV_ONLY=\"from-dotenv\"\nDPE_TEST_DOTENV_ONLY=second\nDPE_TEST_SHELL_WINS=from-dotenv\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Setenv("DPE_TEST_SHELL_WINS", "from-shell")

	if err := loadDotEnvIfPresent(); err != nil {
		t.Fatalf("load .env: %v", err)
	}

	if got := getenv("DPE_TEST_DOTENV_ONLY"); got != "from-dotenv" {
		t.Errorf("getenv(.env-only key) = %q, want first definition %q", got, "from-dotenv")
	}
	if got := getenv("DPE_TEST_SHELL_WINS"); got != "from-shell" {
		t.Errorf("getenv(shell key) = %q, want shell value to win", got)
	}
	// The Oracle client crash fix depends on this: .env must not touch the real environment.
	if _, ok := os.LookupEnv("DPE_TEST_DOTENV_ONLY"); ok {
		t.Errorf(".env value leaked into the process environment")
	}
}
