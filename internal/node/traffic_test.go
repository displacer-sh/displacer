package node

import (
	"net"
	"testing"
	"time"
)

func TestReadSource_Lines_OnlyWithTheProxysSecret(t *testing.T) {
	r := New(nil, "devbox", nil, Options{})
	r.traffic.members = map[string]members{"demo": {at: time.Now(), svc: map[string]string{"172.18.0.5": "api"}}}
	tests := []struct {
		name, line string
		want       string
		wantErr    bool
	}{
		{"proxy", "SW2 s3cret 172.18.0.5\n", "api", false},
		{"unknown caller", "SW2 s3cret 172.18.0.9\n", "", false},
		{"wrong secret", "SW2 guess 172.18.0.5\n", "", true},
		{"no secret", "SW2  172.18.0.5\n", "", true},
		{"older helper", "SW1 172.18.0.5\n", "", true},
		{"raw bytes", "GET / HTTP/1.1\n", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, b := net.Pipe()
			defer func() { _ = a.Close() }()
			go func() { _, _ = b.Write([]byte(tt.line)); _ = b.Close() }()
			got, err := r.readSource(a, "demo", "s3cret")
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Errorf("readSource = %q, %v; want %q, err %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}
