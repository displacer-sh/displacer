package node

import (
	"reflect"
	"testing"
	"time"
)

func TestDecide_Rules_PicksInStopOrder(t *testing.T) {
	// s builds a sleeper of project p: awake and idle unless said otherwise.
	s := func(svc string, ports bool, deps ...string) sleeper {
		return sleeper{name: "p_" + svc, project: "p", service: svc, awake: true, idle: true, ports: ports, deps: deps}
	}
	busy := func(x sleeper) sleeper { x.idle = false; return x }
	never := func(x sleeper) sleeper { x.never = true; return x }
	off := func(x sleeper) sleeper { x.awake = false; return x }
	other := func(x sleeper) sleeper { x.project, x.name = "q", "q_"+x.service; return x }
	tests := []struct {
		name string
		in   []sleeper
		want []string
	}{
		{"idle services, dependents first", []sleeper{s("db", true), s("api", true, "db"), s("web", true, "api")},
			[]string{"p_web", "p_api", "p_db"}},
		{"a busy one keeps nothing else", []sleeper{s("db", true), busy(s("api", true, "db"))}, nil},
		{"a busy caller keeps its dependency", []sleeper{s("db", true), busy(s("api", true, "db")), s("cache", true)},
			[]string{"p_cache"}},
		{"transitively", []sleeper{s("db", true), s("api", true, "db"), busy(s("web", true, "api"))}, nil},
		{"never keeps itself and what it needs", []sleeper{s("db", true), never(s("api", true, "db"))}, nil},
		{"asleep callers don't hold", []sleeper{s("db", true), off(s("api", true, "db"))}, []string{"p_db"}},
		{"another project's caller doesn't hold", []sleeper{s("db", true), other(busy(s("api", true, "db")))}, []string{"p_db"}},
		{"worker follows its dependencies", []sleeper{s("db", true), s("worker", false, "db")},
			[]string{"p_worker", "p_db"}},
		{"worker stays while a dependency stays", []sleeper{busy(s("db", true)), s("worker", false, "db")}, nil},
		{"worker doesn't hold its dependency", []sleeper{s("db", true), busy(s("worker", false, "db"))}, []string{"p_db"}},
		{"worker with dependency asleep already", []sleeper{off(s("db", true)), s("worker", false, "db")}, []string{"p_worker"}},
		{"worker with no dependencies never sleeps", []sleeper{s("cron", false)}, nil},
		{"worker whose dependency is elsewhere stays", []sleeper{s("worker", false, "db")}, nil},
		{"never worker", []sleeper{s("db", true), never(s("worker", false, "db"))}, []string{"p_db"}},
		{"asleep ones aren't stopped again", []sleeper{off(s("db", true))}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, x := range decide(tt.in) {
				got = append(got, x.name)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("decide = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSleepBook_StreamsAndCounters_KeepAwake(t *testing.T) {
	t0 := time.Unix(1000, 0)
	d := time.Minute
	tests := []struct {
		name string
		run  func(b *sleepBook)
		at   time.Duration // after t0
		idle bool
	}{
		{"first seen starts the clock", func(b *sleepBook) { b.observe("c", 5, t0) }, 59 * time.Second, false},
		{"quiet for the window", func(b *sleepBook) { b.observe("c", 5, t0) }, time.Minute, true},
		{"same counters aren't use", func(b *sleepBook) { b.observe("c", 5, t0); b.observe("c", 5, t0.Add(30*time.Second)) }, time.Minute, true},
		{"bytes moved are use", func(b *sleepBook) { b.observe("c", 5, t0); b.observe("c", 9, t0.Add(30*time.Second)) }, time.Minute, false},
		{"a touch is use", func(b *sleepBook) { b.observe("c", 5, t0); b.touch("c", t0.Add(30*time.Second)) }, time.Minute, false},
		{"an open stream keeps it awake", func(b *sleepBook) { b.begin("c") }, time.Hour, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b sleepBook
			tt.run(&b)
			if got := b.idle("c", t0.Add(tt.at), d); got != tt.idle {
				t.Errorf("idle = %v, want %v", got, tt.idle)
			}
		})
	}
}

func TestSleepBook_TryLock_FailsWhileHeld(t *testing.T) {
	var b sleepBook
	if !b.tryLock("c") {
		t.Fatal("free lock not taken")
	}
	if b.tryLock("c") {
		t.Fatal("held lock taken twice")
	}
	b.unlock("c")
	if !b.tryLock("c") {
		t.Fatal("released lock not taken")
	}
}
