package config

import (
	"strings"
	"testing"
)

func TestLoad_PersonalDataKeys(t *testing.T) {
	t.Parallel()
	cfg, err := Load(env(minimalEnv()))
	if err != nil || cfg.PersonalDataKeys.CurrentID() != "dev" || len(cfg.PersonalDataKeys.Keys()["dev"]) != 32 {
		t.Fatalf("Load = %v, %v", cfg.PersonalDataKeys, err)
	}
	w, err := LoadWorker(env(workerEnv(minimalEnv())))
	if err != nil || w.PersonalDataKeys.CurrentID() != "dev" {
		t.Fatalf("LoadWorker = %v, %v", w.PersonalDataKeys, err)
	}
	if strings.Contains(cfg.PersonalDataKeys.String(), "ZGV2") {
		t.Errorf("the ring prints its key: %s", cfg.PersonalDataKeys)
	}

	tests := map[string]struct {
		env  map[string]string
		want string
	}{
		"missing":            {setEnv(minimalEnv(), "PERSONAL_DATA_KEYS", ""), "PERSONAL_DATA_KEYS is required"},
		"short":              {setEnv(minimalEnv(), "PERSONAL_DATA_KEYS", "k1:c2hvcnQ="), `PERSONAL_DATA_KEYS entry "k1"`},
		"production dev key": {setEnv(productionEnv(), "PERSONAL_DATA_KEYS", DevPersonalDataKey), "development key"},
		// One ring's development key never seals another kind of secret.
		"production shipping dev key": {setEnv(productionEnv(), "PERSONAL_DATA_KEYS", DevShippingTokenKey), "development key"},
		"worker missing":              {setEnv(workerEnv(minimalEnv()), "PERSONAL_DATA_KEYS", ""), "PERSONAL_DATA_KEYS is required"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			load := func() error { _, err := Load(env(tt.env)); return err }
			if strings.HasPrefix(name, "worker") {
				load = func() error { _, err := LoadWorker(env(tt.env)); return err }
			}
			if err := load(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func setEnv(e map[string]string, key, value string) map[string]string {
	e[key] = value
	return e
}
