package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	got, err := Load()
	if err != nil {
		t.Fatalf("Load() com ambiente vazio = %v, esperado sem erro", err)
	}
	if got.ProjectID != 332 || got.ActiveInterval != 20*time.Second || got.Workers != 4 {
		t.Errorf("Load() = %+v, esperado os valores padrão", got)
	}
}

func TestLoadOverrides(t *testing.T) {
	t.Setenv("WORKERS", "8")
	t.Setenv("IDLE_MAX", "10m")
	t.Setenv("LOG_LEVEL", "debug")

	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Workers != 8 || got.IdleMax != 10*time.Minute || got.LogLevel.String() != "DEBUG" {
		t.Errorf("Load() = %+v, esperado WORKERS=8 IDLE_MAX=10m LOG_LEVEL=debug", got)
	}
}

func TestLoadInvalid(t *testing.T) {
	testCases := []struct {
		name        string
		environment map[string]string
		wantErr     string
	}{
		{"número inválido", map[string]string{"WORKERS": "quatro"}, "WORKERS"},
		{"duração sem unidade", map[string]string{"IDLE_MIN": "60"}, "IDLE_MIN"},
		{"zero workers", map[string]string{"WORKERS": "0"}, "WORKERS deve ser"},
		{"idle invertido", map[string]string{"IDLE_MIN": "10m", "IDLE_MAX": "1m"}, "IDLE_MIN não pode"},
		{"reporta todos os erros", map[string]string{"WORKERS": "x", "PROJECT_ID": "y"}, "PROJECT_ID"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			for key, value := range testCase.environment {
				t.Setenv(key, value)
			}
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), testCase.wantErr) {
				t.Errorf("Load() erro = %v, esperado contendo %q", err, testCase.wantErr)
			}
		})
	}
}
