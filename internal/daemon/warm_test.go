package daemon

import (
	"reflect"
	"testing"
)

func TestWarmer_Add_DedupsPendingAndSkipsOldAgents(t *testing.T) {
	t.Parallel()
	w := newWarmer()
	w.old["pg"] = true
	w.add(warmJob{id: "demo"}, warmJob{id: "demo", node: "devbox"}, warmJob{id: "demo", node: "pg"})
	w.add(warmJob{id: "demo", node: "devbox"}, warmJob{id: "demo.feat", node: "devbox"})

	var got []warmJob
	for j, ok := w.next(); ok; j, ok = w.next() {
		got = append(got, j)
	}
	want := []warmJob{{id: "demo"}, {id: "demo", node: "devbox"}, {id: "demo.feat", node: "devbox"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("jobs = %+v, want %+v", got, want)
	}
	w.add(warmJob{id: "demo", node: "devbox"}) // done jobs may come again
	if j, ok := w.next(); !ok || j != (warmJob{id: "demo", node: "devbox"}) {
		t.Errorf("next = %+v, %v", j, ok)
	}
}
