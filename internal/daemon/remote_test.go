package daemon

import (
	"strings"
	"testing"

	"displacer.sh/displacer/internal/device"
)

func TestRemoteNode_ByMachines_NamesTheMachineOrSaysWhyNot(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		machines []string
		ref      string
		fromFile string
		roles    string // .displacer/roles.json's remote
		want     string
		wantWhy  string // a substring
		wantErr  bool
	}{
		{name: "no machine", wantWhy: "no team machine"},
		{name: "the only machine", machines: []string{"devbox"}, want: "devbox"},
		{name: "several, none named", machines: []string{"devbox", "pg"}, wantWhy: "several servers (devbox, pg)"},
		{name: "several, named at up", machines: []string{"devbox", "pg"}, ref: "pg", want: "pg"},
		{name: "several, named in the file", machines: []string{"devbox", "pg"}, fromFile: "devbox", want: "devbox"},
		{name: "named but not in the team", machines: []string{"devbox"}, ref: "box", wantErr: true},
		{name: "several, mapped in roles", machines: []string{"devbox", "pg"}, roles: "pg", want: "pg"},
		{name: "the file wins over roles", machines: []string{"devbox", "pg"}, fromFile: "devbox", roles: "pg", want: "devbox"},
		{name: "roles name an unknown machine", machines: []string{"devbox"}, roles: "box", wantWhy: "no team machine named"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var ms []device.MachineInfo
			for _, m := range tt.machines {
				ms = append(ms, device.MachineInfo{Name: m, Addr: m + ":7443"})
			}
			all := serversOf(ms)
			find := func(ref string) (server, error) { return findIn(all, ref) }
			got, why, err := remoteIn(find, tt.ref, tt.fromFile, tt.roles, nil)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("remote = %q, want %q", got, tt.want)
			}
			if tt.wantWhy == "" && why != "" || !strings.Contains(why, tt.wantWhy) {
				t.Errorf("why = %q, want it to say %q", why, tt.wantWhy)
			}
		})
	}
}
