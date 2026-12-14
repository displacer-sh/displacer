package config

import "testing"

func TestVars_Defaults_AsTheEnvFileWritesThem(t *testing.T) {
	got := map[string]string{}
	for _, v := range DefaultVars() {
		got[v.Name] = v.Value
	}
	tests := map[string]string{
		"DISPLACER_CONNECT_TIMEOUT":     "20s",
		"DISPLACER_EVENTS_MAX_AGE":      "720h",
		"DISPLACER_EVENTS_MAX_SIZE":     "64MB",
		"DISPLACER_EVENTS_STDOUT":       "false",
		"DISPLACER_LOG_LEVEL":           "INFO",
		"DISPLACER_MEMORY_PRESSURE":     "80",
		"DISPLACER_ROUTER_LISTEN":       "127.0.0.1:7480",
		"DISPLACER_IDLE_SLEEP":          "2h",
		"DISPLACER_UPDATE_EVERY":        "6h",
		"DISPLACER_IMAGE_CACHE_SIZE":    "20GB",
		"DISPLACER_SERVICE_CPUS":        "1",
		"DISPLACER_CONTROL_CERT_TTL":    "15m",
		"DISPLACER_DB_TEMPLATE_MAX_AGE": "5m",
	}
	for name, want := range tests {
		if got[name] != want {
			t.Errorf("%s = %q, want %q", name, got[name], want)
		}
	}
}

func TestVars_ChangedConfig_ShowsRunningValue(t *testing.T) {
	c, err := Load(map[string]string{"DISPLACER_STATS_EVERY": "90m", "DISPLACER_AUTO_MOVE": "true"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, v := range Vars(c) {
		got[v.Name] = v.Value
	}
	if got["DISPLACER_STATS_EVERY"] != "1h30m" || got["DISPLACER_AUTO_MOVE"] != "true" {
		t.Errorf("vars = %q %q", got["DISPLACER_STATS_EVERY"], got["DISPLACER_AUTO_MOVE"])
	}
}
