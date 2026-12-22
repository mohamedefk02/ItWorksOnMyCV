package config

import "testing"

func TestConfigValidate(t *testing.T) {
	tests := []struct {
		name    string
		cfg     Config
		wantErr bool
	}{
		{
			name: "valid development defaults",
			cfg:  Config{AppEnv: "development", APIPort: "8080", DataDir: "./data"},
		},
		{
			name:    "invalid port",
			cfg:     Config{AppEnv: "development", APIPort: "notaport", DataDir: "./data"},
			wantErr: true,
		},
		{
			name:    "empty data dir",
			cfg:     Config{AppEnv: "development", APIPort: "8080", DataDir: "  "},
			wantErr: true,
		},
		{
			name:    "production requires database url",
			cfg:     Config{AppEnv: "production", APIPort: "8080", DataDir: "/data", SessionSecret: "01234567890123456789012345678901"},
			wantErr: true,
		},
		{
			name:    "production requires strong session secret",
			cfg:     Config{AppEnv: "production", APIPort: "8080", DataDir: "/data", DatabaseURL: "postgres://localhost/db", SessionSecret: "short"},
			wantErr: true,
		},
		{
			name: "valid production config",
			cfg: Config{
				AppEnv:        "production",
				APIPort:       "8080",
				DataDir:       "/data",
				DatabaseURL:   "postgres://localhost/db",
				SessionSecret: "01234567890123456789012345678901",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
