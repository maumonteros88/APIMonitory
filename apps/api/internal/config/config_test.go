package config

import (
	"strings"
	"testing"
)

func TestLoadPort(t *testing.T) {
	tests := []struct {
		name           string
		aspNetCorePort string
		port           string
		wantPort       string
		wantAddr       string
	}{
		{"default when nothing is set", "", "", "8080", ":8080"},
		{"PORT overrides the default", "", "9000", "9000", ":9000"},
		{"ASPNETCORE_PORT binds loopback", "5123", "", "5123", "127.0.0.1:5123"},
		{"ASPNETCORE_PORT wins over PORT", "5123", "9000", "5123", "127.0.0.1:5123"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", "postgres://u:p@localhost:5432/db")
			t.Setenv("API_TOKEN", "test-token")
			t.Setenv("ASPNETCORE_PORT", tt.aspNetCorePort)
			t.Setenv("PORT", tt.port)

			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.Port != tt.wantPort {
				t.Errorf("Port = %q, want %q", cfg.Port, tt.wantPort)
			}
			if cfg.ListenAddr != tt.wantAddr {
				t.Errorf("ListenAddr = %q, want %q", cfg.ListenAddr, tt.wantAddr)
			}
		})
	}
}

func TestLoadSlackWebhookURL(t *testing.T) {
	const secret = "not a url \x7f secret-token"

	tests := []struct {
		name    string
		env     string
		want    string
		wantErr bool
	}{
		{"unset disables alerts", "", "", false},
		{"https URL", "https://chat.example.test/hook/<webhook-token>", "https://chat.example.test/hook/<webhook-token>", false},
		{"http URL for local mocks", "http://127.0.0.1:9999/hook", "http://127.0.0.1:9999/hook", false},
		{"garbage", secret, "", true},
		{"relative", "/hook/secret-token", "", true},
		{"unsupported scheme", "ftp://chat.example.test/secret-token", "", true},
		{"no host", "https:///secret-token", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", "postgres://u:p@localhost:5432/db")
			t.Setenv("API_TOKEN", "test-token")
			t.Setenv("SLACK_WEBHOOK_URL", tt.env)

			cfg, err := Load()
			if tt.wantErr {
				if err == nil {
					t.Fatal("Load: want error, got nil")
				}
				if tt.env != "" && strings.Contains(err.Error(), tt.env) {
					t.Errorf("error %q leaks the webhook value", err)
				}
				if strings.Contains(err.Error(), "secret-token") {
					t.Errorf("error %q leaks part of the webhook value", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.SlackWebhookURL != tt.want {
				t.Errorf("SlackWebhookURL = %q, want %q", cfg.SlackWebhookURL, tt.want)
			}
		})
	}
}
