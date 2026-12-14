package config

import (
	"errors"
	"testing"
	"time"
)

func TestLoad_Update_DefaultsAndChecks(t *testing.T) {
	const key = "U0xRRY1T9jkHxCAWBIYSR4O40Bx2hF3M0ZfcxPcp1Wcf/E1hM6hIh2+T" // a throwaway minisign key
	c, err := Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Update.URL != "" || c.Update.Every != 6*time.Hour || len(c.Update.Keys) != 0 {
		t.Errorf("update defaults = %+v", c.Update)
	}
	tests := []struct {
		name string
		env  map[string]string
		bad  string // the variable reported, or "" for none
	}{
		{"https channel", map[string]string{"DISPLACER_UPDATE_URL": "https://get.example.com/stable/manifest.json"}, ""},
		{"loopback http channel", map[string]string{"DISPLACER_UPDATE_URL": "http://127.0.0.1:57800/manifest.json"}, ""},
		{"plain http channel", map[string]string{"DISPLACER_UPDATE_URL": "http://get.example.com/manifest.json"}, "DISPLACER_UPDATE_URL"},
		{"extra keys", map[string]string{"DISPLACER_UPDATE_KEYS": key + "," + key}, ""},
		{"a bad key", map[string]string{"DISPLACER_UPDATE_KEYS": key + ",nope"}, "DISPLACER_UPDATE_KEYS"},
		{"too often", map[string]string{"DISPLACER_UPDATE_EVERY": "10s"}, "DISPLACER_UPDATE_EVERY"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(tt.env)
			var ve ValidationError
			switch {
			case tt.bad == "" && err != nil:
				t.Fatalf("Load: %v", err)
			case tt.bad != "" && (!errors.As(err, &ve) || ve.Var != tt.bad):
				t.Fatalf("Load = %v, want %s reported", err, tt.bad)
			}
		})
	}
}
