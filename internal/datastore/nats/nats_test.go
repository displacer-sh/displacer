package nats

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/nats-io/nats.go/jetstream"

	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/datastore/datastoretest"
)

func TestEngine_Conformance(t *testing.T) {
	t.Parallel()
	datastoretest.Run(t, datastoretest.Case{
		Engine:    Engine{},
		Image:     "nats:2.12.15",
		Env:       []string{"NATS_PREFIX=app"},
		ClientEnv: []string{"NATS_SUBJECT_PREFIX=app"},
		Cmd:       []string{"-js"},
		Port:      port,
		Rewrites: []datastoretest.Rewrite{
			{In: "app.orders.created", Want: "app--feat-x.orders.created"},
			{In: "app.orders.>", Want: "app--feat-x.orders.>"},
			{In: "APP_ORDERS", Want: "APP--FEAT-X_ORDERS"},
			{In: "app_sessions", Want: "app--feat-x_sessions"},
			{In: "KV_app_sessions", Want: "KV_app--feat-x_sessions"},
		},
		Seed: func(ctx context.Context, s datastore.Server, name string) error {
			return withJS(ctx, s, func(js jetstream.JetStream) error {
				if _, err := js.CreateStream(ctx, jetstream.StreamConfig{Name: strings.ToUpper(name) + "_MARKER", Subjects: []string{name + ".marker.>"}}); err != nil {
					return err
				}
				if _, err := js.Publish(ctx, name+".marker.one", []byte("1")); err != nil {
					return err
				}
				kv, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: name + "_state"})
				if err != nil {
					return err
				}
				_, err = kv.PutString(ctx, "k", "v")
				return err
			})
		},
		Seen: func(ctx context.Context, s datastore.Server, name string) (bool, error) {
			seen := false
			err := withJS(ctx, s, func(js jetstream.JetStream) error {
				st, err := js.Stream(ctx, strings.ToUpper(name)+"_MARKER")
				if errors.Is(err, jetstream.ErrStreamNotFound) {
					return nil
				} else if err != nil {
					return err
				}
				if _, err := st.GetLastMsgForSubject(ctx, name+".marker.one"); err != nil {
					return nil
				}
				kv, err := js.KeyValue(ctx, name+"_state")
				if errors.Is(err, jetstream.ErrBucketNotFound) {
					return nil
				} else if err != nil {
					return err
				}
				e, err := kv.Get(ctx, "k")
				if errors.Is(err, jetstream.ErrKeyNotFound) {
					return nil
				} else if err != nil {
					return err
				}
				seen = string(e.Value()) == "v"
				return nil
			})
			return seen, err
		},
	})
}

func withJS(ctx context.Context, s datastore.Server, f func(jetstream.JetStream) error) error {
	return admin{s: s}.with(ctx, f)
}

func TestEngine_OverlayName_JoinsWithHyphens(t *testing.T) {
	t.Parallel()
	tests := []struct{ base, inst, want string }{
		{"app", "feat/x", "app--feat-x"},
		{"app", "Feat_X", "app--feat-x"},
		{"my_app", "a", "my_app--a"},
	}
	for _, tt := range tests {
		if got := (Engine{}).OverlayName(tt.base, tt.inst); got != tt.want {
			t.Errorf("OverlayName(%q, %q) = %q, want %q", tt.base, tt.inst, got, tt.want)
		}
	}
}

func TestEngine_Rewrite_SubjectsAndNames(t *testing.T) {
	t.Parallel()
	tests := []struct {
		value, want string
		ok          bool
	}{
		{"app.orders.created", "app--x.orders.created", true},
		{"app.>", "app--x.>", true},
		{"APP_ORDERS", "APP--X_ORDERS", true},
		{"app_sessions", "app--x_sessions", true},
		{"App_Mixed", "app--x_Mixed", true},
		{"KV_app_sessions", "KV_app--x_sessions", true},
		{"OBJ_app_files", "OBJ_app--x_files", true},
		{"apps.orders", "apps.orders", false},
		{"application_x", "application_x", false},
		{"app--x.orders", "app--x.orders", false},
		{"app--x_sessions", "app--x_sessions", false},
		{"nats://nats:4222", "nats://nats:4222", false},
		{"orders.app.created", "orders.app.created", false},
	}
	for _, tt := range tests {
		got, ok := Engine{}.Rewrite(tt.value, "app", "app--x")
		if got != tt.want || ok != tt.ok {
			t.Errorf("Rewrite(%q) = %q, %v; want %q, %v", tt.value, got, ok, tt.want, tt.ok)
		}
	}
}

func TestMember_StreamsAndBuckets_ByPrefix(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		cfg  jetstream.StreamConfig
		p    string
		want bool
	}{
		{"base stream", jetstream.StreamConfig{Name: "APP_ORDERS", Subjects: []string{"app.orders.>"}}, "app", true},
		{"worktree's stream isn't the base's", jetstream.StreamConfig{Name: "APP--X_ORDERS", Subjects: []string{"app--x.orders.>"}}, "app", false},
		{"one worktree's isn't another's", jetstream.StreamConfig{Name: "APP--X-Y_ORDERS", Subjects: []string{"app--x-y.orders.>"}}, "app--x", false},
		{"mixed subjects", jetstream.StreamConfig{Name: "APP_MIX", Subjects: []string{"app.a", "other.b"}}, "app", false},
		{"kv bucket", jetstream.StreamConfig{Name: "KV_app_sessions", Subjects: []string{"$KV.app_sessions.>"}}, "app", true},
		{"worktree's kv bucket", jetstream.StreamConfig{Name: "KV_app--x_sessions", Subjects: []string{"$KV.app--x_sessions.>"}}, "app--x", true},
		{"another worktree's kv bucket", jetstream.StreamConfig{Name: "KV_app--x-y_sessions", Subjects: []string{"$KV.app--x-y_sessions.>"}}, "app--x", false},
		{"base kv isn't a worktree's", jetstream.StreamConfig{Name: "KV_app--x_s", Subjects: []string{"$KV.app--x_s.>"}}, "app", false},
		{"object store", jetstream.StreamConfig{Name: "OBJ_app_files", Subjects: []string{"$O.app_files.C.>", "$O.app_files.M.>"}}, "app", true},
		{"displacer's markers", jetstream.StreamConfig{Name: "KV_" + markerBucket, Subjects: []string{"$KV." + markerBucket + ".>"}}, "displacer", false},
	}
	for _, tt := range tests {
		if got := member(tt.cfg, tt.p); got != tt.want {
			t.Errorf("%s: member = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestRenamed_KeyValueStream_MovesBucketAndSubjects(t *testing.T) {
	t.Parallel()
	cfg := jetstream.StreamConfig{
		Name: "KV_app_sessions", Subjects: []string{"$KV.app_sessions.>"},
		RePublish: &jetstream.RePublish{Source: ">", Destination: "app.repub.>"},
		Metadata:  map[string]string{"_nats.ver": "2.12", "owner": "x"},
	}
	got, ok := renamed(cfg, "app", "app--x")
	if !ok || got.Name != "KV_app--x_sessions" || !slices.Equal(got.Subjects, []string{"$KV.app--x_sessions.>"}) {
		t.Fatalf("renamed = %+v, %v", got, ok)
	}
	if got.RePublish.Destination != "app--x.repub.>" || got.RePublish.Source != ">" {
		t.Errorf("RePublish = %+v", got.RePublish)
	}
	if _, ok := got.Metadata["_nats.ver"]; ok || got.Metadata["owner"] != "x" {
		t.Errorf("Metadata = %v", got.Metadata)
	}
	if cfg.Subjects[0] != "$KV.app_sessions.>" {
		t.Errorf("renamed changed its input: %v", cfg.Subjects)
	}
}

func TestRenamed_NameNotUnderPrefix_Refused(t *testing.T) {
	t.Parallel()
	if _, ok := renamed(jetstream.StreamConfig{Name: "ORDERS", Subjects: []string{"app.orders.>"}}, "app", "app--x"); ok {
		t.Error("renamed a stream whose name the app couldn't derive from its prefix")
	}
}

func TestList_Prefixes_SkipsSystemAndWildcards(t *testing.T) {
	t.Parallel()
	got := prefixes(jetstream.StreamConfig{Name: "X", Subjects: []string{"app.a", "*.b", ">", "$SYS.x", "solo"}})
	if !slices.Equal(got, []string{"app", "solo"}) {
		t.Errorf("prefixes = %v", got)
	}
}
