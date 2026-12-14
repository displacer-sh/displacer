package engine

import (
	"io"
	"strings"
	"testing"
)

func TestStandInScript_Ports_OneSocatEachInOrder(t *testing.T) {
	t.Parallel()
	got := StandInScript("10.0.0.1", map[int]int{8080: 40002, 80: 40001}, "s3cret")
	first := strings.Index(got, "TCP-LISTEN:80,")
	second := strings.Index(got, "TCP-LISTEN:8080,")
	if first < 0 || second < 0 || first > second {
		t.Fatalf("socats missing or out of order:\n%s", got)
	}
	for _, want := range []string{"sh /tmp/swfwd 10.0.0.1 40001 s3cret", "sh /tmp/swfwd 10.0.0.1 40002 s3cret", "backlog=1024", StandInTag} {
		if !strings.Contains(got, want) {
			t.Errorf("script lacks %q:\n%s", want, got)
		}
	}
}

func TestStandInScript_NoPorts_Sleeps(t *testing.T) {
	t.Parallel()
	if got := StandInScript("10.0.0.1", nil, "s"); got != "sleep infinity" {
		t.Errorf("script = %q", got)
	}
}

func TestCountReader_Read_CountsBytes(t *testing.T) {
	t.Parallel()
	cr := &CountReader{R: strings.NewReader("hello, volume")}
	b, err := io.ReadAll(cr)
	if err != nil || cr.N != int64(len(b)) || cr.N != 13 {
		t.Errorf("N = %d, read %d, err %v", cr.N, len(b), err)
	}
}
