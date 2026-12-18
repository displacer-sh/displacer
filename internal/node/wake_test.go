package node

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// wakeEngine is an engine of scripted containers, by name: each is seen
// as its looks in turn (then the last for good), and a Start moves it on
// to its looks after starting.
type wakeEngine struct {
	engine.Engine
	mu     sync.Mutex
	cs     map[string]*scripted
	starts []string
}

type scripted struct {
	looks, started []engine.Workload
	logs           string
}

func (e *wakeEngine) Inspect(_ context.Context, id string) (engine.Workload, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c := e.cs[id]
	if c == nil {
		return engine.Workload{}, engine.ErrNotFound
	}
	w := c.looks[0]
	if len(c.looks) > 1 {
		c.looks = c.looks[1:]
	}
	w.ID, w.Name = id, id
	return w, nil
}

func (e *wakeEngine) Start(_ context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.starts = append(e.starts, id)
	c := e.cs[id]
	c.looks = c.started
	return nil
}

func (e *wakeEngine) Logs(_ context.Context, id string, _ int) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cs[id].logs, nil
}

func (e *wakeEngine) List(context.Context, ...string) ([]engine.Workload, error) { return nil, nil }

const pgLog = `Error: Database is uninitialized and superuser password is not specified.
       You must specify POSTGRES_PASSWORD to a non-empty value for the
       superuser. For example, "-e POSTGRES_PASSWORD=password" on "docker run".
`

func TestEnsureUp_DependencyStates_WakesOnlySleepersAndWaitsAsAsked(t *testing.T) {
	t.Parallel()
	labels := func(service string, kv ...string) map[string]string {
		l := map[string]string{LabelService: service}
		for i := 0; i+1 < len(kv); i += 2 {
			l[kv[i]] = kv[i+1]
		}
		return l
	}
	look := func(st engine.State, health string, restarts int, l map[string]string) engine.Workload {
		return engine.Workload{State: st, Health: health, Restarts: restarts, Labels: l}
	}
	db := labels("db")
	running := look(engine.StateRunning, "", 0, db)
	asleep := look(engine.StateExited, "", 0, db)
	looping := look(engine.StateRestarting, "", restartLimit+1, db)
	tests := []struct {
		name      string
		db        scripted
		need      need
		wantErr   string // "" is no error
		wantStart bool
	}{
		{"running, needed ready: nothing to do", scripted{looks: []engine.Workload{running}}, needReady, "", false},
		{"restarting, needed started: left to its engine", scripted{looks: []engine.Workload{looping}}, needStarted, "", false},
		{"restarting, needed ready: fails at once with its log", scripted{looks: []engine.Workload{looping}, logs: pgLog}, needReady,
			"db keeps restarting (9 restarts): Error: Database is uninitialized and superuser password is not specified.", false},
		{"restarting a little, then running: waited for", scripted{looks: []engine.Workload{
			look(engine.StateRestarting, "", 1, db), look(engine.StateRestarting, "", 2, db), running}}, needReady, "", false},
		{"asleep, needed started: started, not waited for", scripted{looks: []engine.Workload{asleep},
			started: []engine.Workload{look(engine.StateRunning, engine.HealthStarting, 0, db)}}, needStarted, "", true},
		{"asleep, needed ready: woken and waited for", scripted{looks: []engine.Workload{asleep},
			started: []engine.Workload{look(engine.StateRunning, engine.HealthStarting, 0, db), look(engine.StateRunning, engine.HealthHealthy, 0, db)}}, needReady, "", true},
		{"asleep, needed ready, crash loops as it wakes", scripted{looks: []engine.Workload{asleep}, logs: pgLog,
			started: []engine.Workload{look(engine.StateRestarting, "", 3, db), look(engine.StateRestarting, "", restartLimit, db)}}, needReady, "db keeps restarting (8 restarts)", true},
		{"asleep, needed ready, never ready", scripted{looks: []engine.Workload{asleep},
			started: []engine.Workload{look(engine.StateRunning, engine.HealthStarting, 0, db)}}, needReady, "not ready after waking", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := &wakeEngine{cs: map[string]*scripted{}}
			r := New(e, "box", nil, Options{ReadyTimeout: time.Second})
			c := tt.db
			e.cs[r.containerName("demo", "db", "service")] = &c

			start := time.Now()
			err := r.ensureUp(context.Background(), "demo", "db", tt.need, map[string]bool{})

			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("ensureUp = %v, want %q", err, tt.wantErr)
			}
			if got := len(e.starts) > 0; got != tt.wantStart {
				t.Errorf("started %v, want %v", e.starts, tt.wantStart)
			}
			if strings.Contains(tt.wantErr, "keeps restarting") && time.Since(start) > 500*time.Millisecond {
				t.Errorf("took %s to see it keeps restarting", time.Since(start))
			}
		})
	}
}

func TestEnsureUp_WakingADependent_DependenciesWaitedByCondition(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		conds   map[string]string // api's conditions label; nil: none, from an older laptop
		wantErr string
	}{
		{"service_started: db started, api woken", map[string]string{"db": wire.DependsStarted}, ""},
		{"service_healthy: db never healthy", map[string]string{"db": wire.DependsHealthy}, "waking db for api"},
		{"no conditions: db waited for as before", nil, "waking db for api"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := &wakeEngine{cs: map[string]*scripted{}}
			r := New(e, "box", nil, Options{ReadyTimeout: 700 * time.Millisecond})
			api := map[string]string{LabelService: "api", LabelDepends: "db"}
			if tt.conds != nil {
				api[LabelConditions] = joinConditions(tt.conds)
			}
			db := map[string]string{LabelService: "db"}
			e.cs[r.containerName("demo", "api", "service")] = &scripted{
				looks:   []engine.Workload{{State: engine.StateExited, Labels: api}},
				started: []engine.Workload{{State: engine.StateRunning, Labels: api}},
			}
			e.cs[r.containerName("demo", "db", "service")] = &scripted{
				looks:   []engine.Workload{{State: engine.StateExited, Labels: db}},
				started: []engine.Workload{{State: engine.StateRunning, Health: engine.HealthStarting, Labels: db}},
			}

			err := r.ensureAwake(context.Background(), "demo", "api", map[string]bool{})

			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("ensureAwake = %v, want %q", err, tt.wantErr)
			}
			if len(e.starts) == 0 || e.starts[0] != r.containerName("demo", "db", "service") {
				t.Errorf("starts %v, want db first", e.starts)
			}
		})
	}
}

func TestRunService_Conditions_KeptInALabel(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		conds     map[string]string
		wantLabel string
		wantHas   bool
	}{
		{"from a laptop that sends them", map[string]string{"db": wire.DependsHealthy, "cache": wire.DependsStarted}, "cache=started,db=healthy", true},
		{"from an older laptop", nil, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f, d := newFakeDocker(t)
			r := New(d, "box", nil, Options{ReadyTimeout: 5 * time.Second})
			spec := wire.ServiceSpec{Project: "demo", Service: "api", Image: "x", DependsOn: []string{"cache", "db"}, Conditions: tt.conds}
			if err := r.RunService(context.Background(), spec); err != nil {
				t.Fatal(err)
			}
			got, has := f.created[0].Labels[LabelConditions]
			if got != tt.wantLabel || has != tt.wantHas {
				t.Errorf("conditions label = %q (%v), want %q (%v)", got, has, tt.wantLabel, tt.wantHas)
			}
		})
	}
}

func TestNeedOf_Conditions_ReadyUnlessTheySaySo(t *testing.T) {
	t.Parallel()
	conds := labelConditions(map[string]string{LabelConditions: joinConditions(map[string]string{
		"cache": wire.DependsStarted, "db": wire.DependsHealthy, "migrate": wire.DependsCompleted})})
	tests := []struct {
		conds map[string]string
		dep   string
		want  need
	}{
		{conds, "cache", needStarted},
		{conds, "db", needReady},
		{conds, "migrate", needStarted},
		{conds, "other", needReady},
		{nil, "cache", needReady},
		{labelConditions(map[string]string{}), "cache", needReady},
	}
	for _, tt := range tests {
		if got := needOf(tt.conds, tt.dep); got != tt.want {
			t.Errorf("needOf(%v, %s) = %v, want %v", tt.conds, tt.dep, got, tt.want)
		}
	}
}

func TestTellingLine_Logs_ErrorLineElseLast(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, logs, want string }{
		{"postgres without a password", pgLog, "Error: Database is uninitialized and superuser password is not specified."},
		{"no error: the last line", "starting\nlistening on 5432\n\n", "listening on 5432"},
		{"a later fatal wins", "error: first\nFATAL: second\nbye\n", "FATAL: second"},
		{"nothing", "", ""},
		{"long", strings.Repeat("x", 300), strings.Repeat("x", 200) + "…"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tellingLine(tt.logs); got != tt.want {
				t.Errorf("tellingLine = %q, want %q", got, tt.want)
			}
		})
	}
}
