package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteEnvFile_SetsRemovesAndKeepsTheRest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", ".env")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	before := "# my settings\nDISPLACER_LOG_LEVEL=DEBUG\nexport DISPLACER_NODE=old\n\nOTHER=1\n"
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	err := WriteEnvFile(path, map[string]string{
		"DISPLACER_NODE": "", "DISPLACER_LOG_LEVEL": "WARN", "DISPLACER_PROXY_IMAGE": `a b "c" $d`,
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	want := "# my settings\nDISPLACER_LOG_LEVEL=WARN\n\nOTHER=1\nDISPLACER_PROXY_IMAGE=\"a b \\\"c\\\" \\$d\"\n"
	if string(got) != want {
		t.Errorf("file\n%s\nwant\n%s", got, want)
	}
	vars, err := ReadEnvFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if vars["DISPLACER_PROXY_IMAGE"] != `a b "c" $d` || vars["OTHER"] != "1" || vars["DISPLACER_NODE"] != "" {
		t.Errorf("read back %v", vars)
	}
}

func TestWriteEnvFile_Missing_CreatesIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", ".env")
	if err := WriteEnvFile(path, map[string]string{"DISPLACER_STATS_EVERY": "10s", "DISPLACER_NODE": ""}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "DISPLACER_STATS_EVERY=10s\n" {
		t.Errorf("file %q", got)
	}
	if vars, err := ReadEnvFile(filepath.Join(t.TempDir(), "none")); err != nil || len(vars) != 0 {
		t.Errorf("missing file: %v, %v", vars, err)
	}
}
