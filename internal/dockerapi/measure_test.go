package dockerapi

import "testing"

func TestParseDu_Output_Bytes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		out     string
		want    int64
		wantErr bool
	}{
		{"819204\t/v\n", 819204 * 1024, false},
		{"4 /v", 4096, false},
		{"", 0, true},
		{"du: can't open '/v': No such file", 0, true},
	}
	for _, tt := range tests {
		got, err := parseDu(tt.out)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("%q: %d, %v; want %d, error %v", tt.out, got, err, tt.want, tt.wantErr)
		}
	}
}
