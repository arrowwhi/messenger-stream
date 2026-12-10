package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestApplyConnDefaults(t *testing.T) {
	tests := []struct {
		name        string
		dsn         string
		wantAppName string
		wantTimeout time.Duration
	}{
		{
			name:        "url without params",
			dsn:         "postgres://u:p@localhost:5432/stream?sslmode=disable",
			wantAppName: applicationName,
			wantTimeout: connectTimeout,
		},
		{
			name:        "key=value without params",
			dsn:         "host=localhost port=5432 user=u password=p dbname=stream sslmode=disable",
			wantAppName: applicationName,
			wantTimeout: connectTimeout,
		},
		{
			name:        "url with explicit params",
			dsn:         "postgres://u:p@localhost:5432/stream?application_name=custom&connect_timeout=9",
			wantAppName: "custom",
			wantTimeout: 9 * time.Second,
		},
		{
			name:        "key=value with explicit params",
			dsn:         "host=localhost user=u dbname=stream application_name=custom connect_timeout=9",
			wantAppName: "custom",
			wantTimeout: 9 * time.Second,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("PGAPPNAME", "")
			t.Setenv("PGCONNECT_TIMEOUT", "")

			cc, err := pgx.ParseConfig(tt.dsn)
			if err != nil {
				t.Fatalf("ParseConfig: %v", err)
			}

			if err := applyConnDefaults(context.Background(), cc); err != nil {
				t.Fatalf("applyConnDefaults: %v", err)
			}

			if got := cc.RuntimeParams["application_name"]; got != tt.wantAppName {
				t.Errorf("application_name = %q, want %q", got, tt.wantAppName)
			}
			if cc.ConnectTimeout != tt.wantTimeout {
				t.Errorf("ConnectTimeout = %s, want %s", cc.ConnectTimeout, tt.wantTimeout)
			}
		})
	}
}
