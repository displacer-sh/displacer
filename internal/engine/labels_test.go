package engine

import "testing"

func TestStamp_Labels_AddsVersionWithoutChangingInput(t *testing.T) {
	t.Parallel()
	in := map[string]string{"io.displacer.project": "p"}
	out := Stamp(in)
	if out[LabelSchema] != "1" || out["io.displacer.project"] != "p" {
		t.Fatalf("out = %v", out)
	}
	if _, ok := in[LabelSchema]; ok {
		t.Fatal("input was changed")
	}
	if Stamp(nil)[LabelSchema] != "1" {
		t.Fatal("nil labels not stamped")
	}
}

func TestSchemaOf_Labels_MissingOrBadIsVersion1(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		labels map[string]string
		want   int
	}{
		{"missing", map[string]string{}, 1},
		{"nil", nil, 1},
		{"one", map[string]string{LabelSchema: "1"}, 1},
		{"newer", map[string]string{LabelSchema: "7"}, 7},
		{"garbage", map[string]string{LabelSchema: "x"}, 1},
		{"zero", map[string]string{LabelSchema: "0"}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SchemaOf(tt.labels); got != tt.want {
				t.Errorf("SchemaOf = %d, want %d", got, tt.want)
			}
		})
	}
}
