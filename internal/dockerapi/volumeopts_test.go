package dockerapi

import (
	"errors"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/engine"
)

func TestVolumeFit_Existing_KeptRemadeOrRefused(t *testing.T) {
	t.Parallel()
	tmpfs := map[string]string{"type": "tmpfs", "device": "tmpfs"}
	nfs := map[string]string{"type": "nfs", "o": "addr=10.0.0.2", "device": ":/export"}
	tests := []struct {
		name   string
		want   engine.VolumeOptions
		driver string
		opts   map[string]string
		fit    volumeFitness
	}{
		{"plain asked, plain there", engine.VolumeOptions{}, "local", nil, volumeKeep},
		{"labels don't count", engine.VolumeOptions{Labels: map[string]string{"a": "b"}}, "local", map[string]string{}, volumeKeep},
		{"tmpfs there", engine.VolumeOptions{DriverOpts: tmpfs}, "local", tmpfs, volumeKeep},
		{"local named or not", engine.VolumeOptions{Driver: "local", DriverOpts: tmpfs}, "local", tmpfs, volumeKeep},
		{"tmpfs asked, plain there", engine.VolumeOptions{DriverOpts: tmpfs}, "local", nil, volumeRemake},
		{"nfs asked, plain there", engine.VolumeOptions{DriverOpts: nfs}, "local", nil, volumeRefuse},
		{"plain asked, tmpfs there", engine.VolumeOptions{}, "local", tmpfs, volumeRefuse},
		{"plugin asked, local there", engine.VolumeOptions{Driver: "rexray/ebs"}, "local", nil, volumeRefuse},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := volumeFit(tt.want, tt.driver, tt.opts); got != tt.fit {
				t.Errorf("volumeFit = %d, want %d", got, tt.fit)
			}
		})
	}
}

func TestVolumeCreateErr_Driver_SaysWhatToCheck(t *testing.T) {
	t.Parallel()
	cause := errors.New(`plugin "rexray/ebs" not found`)
	tests := []struct {
		name string
		o    engine.VolumeOptions
		want []string
	}{
		{"plugin", engine.VolumeOptions{Driver: "rexray/ebs"}, []string{"volume dx_a_data", "volume driver rexray/ebs", "not found", "docker plugin ls"}},
		{"local opts", engine.VolumeOptions{DriverOpts: map[string]string{"type": "nfs", "device": ":/x"}},
			[]string{"volume dx_a_data", "driver local and driver_opts device=:/x, type=nfs", "not found"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := volumeCreateErr("dx_a_data", tt.o, cause)
			if !errors.Is(err, cause) {
				t.Errorf("%v doesn't wrap the cause", err)
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("%q lacks %q", err, w)
				}
			}
		})
	}
}
