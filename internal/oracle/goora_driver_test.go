package oracle

import (
	"net/url"
	"testing"
)

func TestBuildConnStringUsesConnectionTimeoutOnly(t *testing.T) {
	cases := []struct {
		name string
		cfg  ConnConfig
	}{
		{
			name: "direct",
			cfg: ConnConfig{
				ConnType:       "direct",
				Host:           "10.0.0.1",
				Port:           1521,
				ServiceName:    "ORCL",
				Username:       "APP",
				Password:       "SECRET",
				TimeoutSeconds: 15,
			},
		},
		{
			name: "tns",
			cfg: ConnConfig{
				ConnType:       "tns",
				TNSDescriptor:  "(DESCRIPTION=(ADDRESS=(PROTOCOL=TCP)(HOST=10.0.0.1)(PORT=1521))(CONNECT_DATA=(SERVICE_NAME=ORCL)))",
				Username:       "APP",
				Password:       "SECRET",
				TimeoutSeconds: 15,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn, err := BuildConnString(tc.cfg)
			if err != nil {
				t.Fatalf("BuildConnString failed: %v", err)
			}
			u, err := url.Parse(dsn)
			if err != nil {
				t.Fatalf("parse DSN %q: %v", dsn, err)
			}
			q := u.Query()
			if got := q.Get("CONNECTION TIMEOUT"); got != "15" {
				t.Fatalf("expected CONNECTION TIMEOUT=15, got %q (dsn=%s)", got, dsn)
			}
			if got := q.Get("TIMEOUT"); got != "" {
				t.Fatalf("expected no bare TIMEOUT socket read timeout param, got %q (dsn=%s)", got, dsn)
			}
		})
	}
}
