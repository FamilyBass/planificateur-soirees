package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDotEnv(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(p, []byte("# commentaire\r\nFP_TEST_A=un\r\nexport FP_TEST_B=\"deux mots\"\nFP_TEST_C=\nFP_TEST_D=env-fichier\n"), 0o600)
	t.Setenv("FP_TEST_D", "env-reel")
	os.Unsetenv("FP_TEST_A")
	os.Unsetenv("FP_TEST_B")
	t.Cleanup(func() { os.Unsetenv("FP_TEST_A"); os.Unsetenv("FP_TEST_B") })

	if err := LoadDotEnv(p); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("FP_TEST_A") != "un" || os.Getenv("FP_TEST_B") != "deux mots" {
		t.Fatalf("valeurs mal lues: %q %q", os.Getenv("FP_TEST_A"), os.Getenv("FP_TEST_B"))
	}
	if os.Getenv("FP_TEST_D") != "env-reel" {
		t.Fatal("l'environnement réel doit rester prioritaire")
	}
	if err := LoadDotEnv(filepath.Join(t.TempDir(), "absent")); err != nil {
		t.Fatalf("fichier absent doit être ignoré: %v", err)
	}
}
