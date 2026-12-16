package kafka

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/datastore/datastoretest"
)

// rewrites are client settings naming the base prefix "app" or its topics.
var rewrites = []datastoretest.Rewrite{
	{In: "app.orders", Want: "app--feat-x.orders"},
	{In: "app.orders,app.events", Want: "app--feat-x.orders,app--feat-x.events"},
	{In: "other.x, app.orders", Want: "other.x, app--feat-x.orders"},
}

// kraft is a single-node KRaft broker's settings, as apache/kafka and
// cp-kafka read them, advertised on localhost so the tools in the
// container reach it.
var kraft = []string{
	"TOPIC_PREFIX=app",
	"CLUSTER_ID=5L6g3nShT-eMCtK--X86sw",
	"KAFKA_NODE_ID=1",
	"KAFKA_PROCESS_ROLES=broker,controller",
	"KAFKA_LISTENERS=PLAINTEXT://:9092,CONTROLLER://:9093",
	"KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://localhost:9092",
	"KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER",
	"KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT",
	"KAFKA_CONTROLLER_QUORUM_VOTERS=1@localhost:9093",
	"KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=1",
	"KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR=1",
	"KAFKA_TRANSACTION_STATE_LOG_MIN_ISR=1",
	"KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS=0",
}

func TestEngine_Conformance(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		image string
		env   []string
	}{
		{"apache", "apache/kafka:4.1.1", kraft},
		{"confluent", "confluentinc/cp-kafka:8.1.0", kraft},
		{"bitnami", "bitnamilegacy/kafka:4.0.0", []string{
			"TOPIC_PREFIX=app",
			"KAFKA_CFG_NODE_ID=0",
			"KAFKA_CFG_PROCESS_ROLES=controller,broker",
			"KAFKA_CFG_LISTENERS=PLAINTEXT://:9092,CONTROLLER://:9093",
			"KAFKA_CFG_ADVERTISED_LISTENERS=PLAINTEXT://localhost:9092",
			"KAFKA_CFG_LISTENER_SECURITY_PROTOCOL_MAP=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT",
			"KAFKA_CFG_CONTROLLER_QUORUM_VOTERS=0@localhost:9093",
			"KAFKA_CFG_CONTROLLER_LISTENER_NAMES=CONTROLLER",
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			datastoretest.Run(t, datastoretest.Case{
				Engine: Engine{}, Image: c.image, Env: c.env, Port: 9092,
				Ready: 3 * time.Minute, Rewrites: rewrites,
				ClientEnv: []string{"TOPIC_PREFIX=app"},
				Seed:      kafkaSeed, Seen: kafkaSeen,
			})
		})
	}
}

func TestRedpanda_Conformance(t *testing.T) {
	t.Parallel()
	datastoretest.Run(t, datastoretest.Case{
		Engine: Redpanda{},
		Image:  "redpandadata/redpanda:v25.2.10",
		Env:    []string{"TOPIC_PREFIX=app"},
		Cmd:    []string{"redpanda", "start", "--mode", "dev-container", "--smp", "1"},
		Port:   9092, Rewrites: rewrites, ClientEnv: []string{"TOPIC_PREFIX=app"},
		Seed: func(ctx context.Context, s datastore.Server, ref string) error {
			topic := ref + ".marker"
			if _, err := s.Exec(ctx, []string{"rpk", "topic", "create", topic, "-p", "2", "-c", "retention.ms=86400000"}); err != nil {
				return err
			}
			_, err := s.Exec(ctx, []string{"sh", "-c", `echo marker | rpk topic produce "$1"`, "sh", topic})
			return err
		},
		Seen: func(ctx context.Context, s datastore.Server, ref string) (bool, error) {
			out, err := s.Exec(ctx, []string{"rpk", "topic", "describe", ref + ".marker", "-p", "--format", "json"})
			if err != nil {
				return false, err
			}
			var ds []struct {
				Summary    struct{ Error string }
				Partitions []struct {
					HighWatermark int64 `json:"high_watermark"`
				}
			}
			if err := json.Unmarshal([]byte(out), &ds); err != nil || len(ds) != 1 {
				return false, fmt.Errorf("rpk topic describe: %v: %s", err, out)
			}
			if ds[0].Summary.Error != "" {
				return false, fmt.Errorf("%s.marker: %s", ref, ds[0].Summary.Error)
			}
			if len(ds[0].Partitions) != 2 {
				return false, fmt.Errorf("%s.marker has %d partitions, want Seed's 2", ref, len(ds[0].Partitions))
			}
			var n int64
			for _, p := range ds[0].Partitions {
				n += p.HighWatermark
			}
			return n > 0, nil
		},
	})
}

// kafkaSeed makes topic <name>.marker, with config a copy must keep, and
// puts a message in it.
func kafkaSeed(ctx context.Context, s datastore.Server, ref string) error {
	topic := ref + ".marker"
	_, err := kafkaTool(ctx, s.Exec, bootstrap(s), "", "kafka-topics", "--create", "--if-not-exists", "--topic", topic,
		"--partitions", "2", "--replication-factor", "1", "--config", "retention.ms=86400000")
	if err != nil {
		return err
	}
	_, err = kafkaTool(ctx, s.Exec, bootstrap(s), `echo marker | kafka kafka-console-producer --topic "$1"`, topic)
	return err
}

// kafkaSeen reports whether <name>.marker holds a message. A store
// without the topic, or with another layout, is an error: a fresh one
// must have it as Seed made it, empty.
func kafkaSeen(ctx context.Context, s datastore.Server, ref string) (bool, error) {
	out, err := kafkaTool(ctx, s.Exec, bootstrap(s), "", "kafka-get-offsets", "--topic", ref+".marker")
	if err != nil {
		return false, err
	}
	if parts := strings.Count(out, "\n") + 1; parts != 2 {
		return false, fmt.Errorf("%s.marker has %d partitions, want Seed's 2", ref, parts)
	}
	var n int64
	for line := range strings.Lines(out) {
		f := strings.Split(strings.TrimSpace(line), ":")
		off, err := strconv.ParseInt(f[len(f)-1], 10, 64)
		if err != nil {
			return false, fmt.Errorf("kafka-get-offsets: %q", line)
		}
		n += off
	}
	return n > 0, nil
}

func TestNames_OverlayName_JoinsWithHyphens(t *testing.T) {
	t.Parallel()
	e := Engine{}
	tests := []struct{ base, inst, want string }{
		{"app", "feat-x", "app--feat-x"},
		{"app", "Feat/X_2", "app--feat-x-2"},
		{"my_app", "fix.1", "my_app--fix-1"},
	}
	for _, tt := range tests {
		if got := e.OverlayName(tt.base, tt.inst); got != tt.want {
			t.Errorf("OverlayName(%q, %q) = %q, want %q", tt.base, tt.inst, got, tt.want)
		}
		if !e.Owns(tt.base, tt.want) {
			t.Errorf("Owns(%q, %q) = false", tt.base, tt.want)
		}
	}
	if long := e.OverlayName("app", strings.Repeat("x", 300)); len(long) != maxPrefix {
		t.Errorf("long OverlayName is %d bytes, want %d", len(long), maxPrefix)
	}
	for _, n := range []string{"app", "app--", "app--Feat", "app--x.y", "app--x-kept-1", "app-x", "other--x"} {
		if e.Owns("app", n) {
			t.Errorf("Owns(app, %q) = true", n)
		}
	}
}

func TestNames_Rewrite_TopicsUnderThePrefix(t *testing.T) {
	t.Parallel()
	to := "app--feat-x"
	tests := []struct {
		value, want string
		ok          bool
	}{
		{"app.orders", "app--feat-x.orders", true},
		{"app.", "app--feat-x.", true},
		{"app.orders,app.events", "app--feat-x.orders,app--feat-x.events", true},
		{"other.x, app.orders ,app.a.b", "other.x, app--feat-x.orders ,app--feat-x.a.b", true},
		{"app", "app", false},
		{"apples.x", "apples.x", false},
		{"app--feat-x.orders", "app--feat-x.orders", false},
		{"app.internal:9092", "app.internal:9092", false},
		{"kafka://app.internal:9092", "kafka://app.internal:9092", false},
		{"https://example.com/app", "https://example.com/app", false},
		{"other.orders", "other.orders", false},
	}
	for _, tt := range tests {
		got, ok := Engine{}.Rewrite(tt.value, "app", to)
		if got != tt.want || ok != tt.ok {
			t.Errorf("Rewrite(%q) = %q, %v; want %q, %v", tt.value, got, ok, tt.want, tt.ok)
		}
	}
}

func TestPrefixes_TopicNames_DistinctStores(t *testing.T) {
	t.Parallel()
	got := prefixes("app", []string{"app.orders", "app.events", "app--feat-x.orders", "app--feat-x.a.b",
		"app--fix.orders", "app--nodot", "apples.x", "app-x.y", "other.app.z"})
	want := []string{"app", "app--feat-x", "app--fix"}
	if !slices.Equal(got, want) {
		t.Errorf("prefixes = %v, want %v", got, want)
	}
}

func TestParseDescribe_SummaryLine_Layout(t *testing.T) {
	t.Parallel()
	line := "Topic: app.orders\tTopicId: GJOZHxUzTQqeGHK1BuBEnw\tPartitionCount: 3\tReplicationFactor: 1\t" +
		"Configs: min.insync.replicas=1,cleanup.policy=compact,delete,retention.ms=1000000\n"
	got, err := parseDescribe(line)
	if err != nil {
		t.Fatal(err)
	}
	want := topic{Name: "app.orders", Partitions: 3, Replicas: 1,
		Configs: []string{"min.insync.replicas=1", "cleanup.policy=compact,delete", "retention.ms=1000000"}}
	if got.Name != want.Name || got.Partitions != want.Partitions || got.Replicas != want.Replicas || !slices.Equal(got.Configs, want.Configs) {
		t.Errorf("parseDescribe = %+v, want %+v", got, want)
	}
	if _, err := parseDescribe("Topic: x\tPartitionCount: many"); err == nil {
		t.Error("parseDescribe took a bad partition count")
	}
	if got, _ := parseDescribe("Topic: x\tPartitionCount: 1\tReplicationFactor: 1\tConfigs: "); len(got.Configs) != 0 {
		t.Errorf("empty Configs = %v", got.Configs)
	}
}

func TestAdmin_CreateFrom_RefusesToCopy(t *testing.T) {
	t.Parallel()
	a := Engine{}.Admin(datastore.Server{Config: datastore.Config{Name: "app"}})
	if st, err := a.Create(context.Background(), "app--x", "app"); st.Created || err == nil {
		t.Errorf("Create from app = %v, %v; want an error", st, err)
	}
}

func TestNames_Defaults_ClientsThenServer(t *testing.T) {
	t.Parallel()
	env := func(m map[string]string) datastore.Env { return func(k string) string { return m[k] } }
	e := Engine{}
	if got := e.Defaults(env(map[string]string{"TOPIC_PREFIX": "srv"}), env(map[string]string{"TOPIC_PREFIX": "cli"})); got.Name != "cli" {
		t.Errorf("Defaults with both = %q, want cli", got.Name)
	}
	if got := e.Defaults(env(map[string]string{"TOPIC_PREFIX": "srv"}), env(nil)); got.Name != "srv" {
		t.Errorf("Defaults server only = %q, want srv", got.Name)
	}
}

func TestBootstrap_PortAndOption_Address(t *testing.T) {
	t.Parallel()
	if got := bootstrap(datastore.Server{Port: 19092}); got != "localhost:19092" {
		t.Errorf("bootstrap = %q", got)
	}
	s := datastore.Server{Port: 9092, Config: datastore.Config{Options: map[string]string{"bootstrap": "kafka:29092"}}}
	if got := bootstrap(s); got != "kafka:29092" {
		t.Errorf("bootstrap with option = %q", got)
	}
}
