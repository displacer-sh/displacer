package kafka

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"displacer.sh/displacer/internal/datastore"
)

// kafkaShell runs Kafka's tool "$1" with the rest of the arguments,
// wherever the image keeps it: /opt/kafka/bin (apache/kafka),
// /opt/bitnami/kafka/bin (bitnami) or /usr/bin without .sh (cp-kafka).
const kafkaShell = `kafka() {
	tool=$1; shift
	for t in /opt/kafka/bin/$tool.sh /opt/bitnami/kafka/bin/$tool.sh /usr/bin/$tool; do
		if [ -x "$t" ]; then "$t" --bootstrap-server "$BOOTSTRAP" "$@"; return; fi
	done
	echo "$tool: not found in this image" >&2; return 127
}
`

// toolEnv keeps the broker's own JVM settings off the tools: a JMX port
// the broker holds, or its heap.
var toolEnv = []string{"JMX_PORT=", "KAFKA_JMX_OPTS=", "KAFKA_HEAP_OPTS=-Xmx256m"}

// kafkaTool runs one of Kafka's tools in the container. script, when not
// "", is shell to run instead, with kafka() defined and args as "$@".
func kafkaTool(ctx context.Context, exec datastore.Exec, addr, script string, args ...string) (string, error) {
	if script == "" {
		script = `kafka "$@"`
	}
	cmd := append([]string{"sh", "-c", kafkaShell + script, "sh"}, args...)
	return exec(ctx, cmd, append([]string{"BOOTSTRAP=" + addr}, toolEnv...)...)
}

// kafkaTopics is the broker as kafka-topics sees it.
type kafkaTopics struct {
	exec datastore.Exec
	addr string
}

func (k kafkaTopics) ready(ctx context.Context) error {
	_, err := kafkaTool(ctx, k.exec, k.addr, "", "kafka-topics", "--list", "--topic", "^$")
	return err
}

func (k kafkaTopics) topics(ctx context.Context, pattern string) ([]string, error) {
	out, err := kafkaTool(ctx, k.exec, k.addr, "", "kafka-topics", "--list", "--exclude-internal", "--topic", pattern)
	return strings.Fields(out), err
}

// describe keeps only the topics' summary lines, which say their layout:
// there is a line for each partition as well.
func (k kafkaTopics) describe(ctx context.Context, pattern string) ([]topic, error) {
	out, err := kafkaTool(ctx, k.exec, k.addr, `out=$(kafka "$@") || exit; printf '%s\n' "$out" | grep PartitionCount || true`,
		"kafka-topics", "--describe", "--if-exists", "--exclude-internal", "--topic", pattern)
	if err != nil {
		return nil, err
	}
	var ts []topic
	for line := range strings.Lines(out) {
		t, err := parseDescribe(line)
		if err != nil {
			return nil, err
		}
		ts = append(ts, t)
	}
	return ts, nil
}

// parseDescribe reads a kafka-topics --describe summary line: tab-separated
// "Key: value" fields, Configs a comma-separated list whose values may
// hold commas themselves ("cleanup.policy=compact,delete").
func parseDescribe(line string) (topic, error) {
	var t topic
	for f := range strings.SplitSeq(strings.TrimSpace(line), "\t") {
		k, v, _ := strings.Cut(f, ":")
		v = strings.TrimSpace(v)
		var err error
		switch k {
		case "Topic":
			t.Name = v
		case "PartitionCount":
			t.Partitions, err = strconv.Atoi(v)
		case "ReplicationFactor":
			t.Replicas, err = strconv.Atoi(v)
		case "Configs":
			t.Configs = splitConfigs(v)
		}
		if err != nil {
			return t, fmt.Errorf("kafka-topics --describe: %q: %w", line, err)
		}
	}
	if t.Name == "" || t.Partitions == 0 {
		return t, fmt.Errorf("kafka-topics --describe: can't read %q", line)
	}
	return t, nil
}

// splitConfigs splits "a=1,b=x,y,c=2" into a=1, b=x,y and c=2: a part with
// no "=" belongs to the value before it.
func splitConfigs(s string) []string {
	var out []string
	for p := range strings.SplitSeq(s, ",") {
		switch {
		case p == "":
		case strings.Contains(p, "=") || len(out) == 0:
			out = append(out, p)
		default:
			out[len(out)-1] += "," + p
		}
	}
	return out
}

func (k kafkaTopics) create(ctx context.Context, t topic) error {
	args := []string{"kafka-topics", "--create", "--if-not-exists", "--topic", t.Name,
		"--partitions", strconv.Itoa(t.Partitions), "--replication-factor", strconv.Itoa(t.Replicas)}
	for _, c := range t.Configs {
		args = append(args, "--config", c)
	}
	_, err := kafkaTool(ctx, k.exec, k.addr, "", args...)
	return err
}

func (k kafkaTopics) remove(ctx context.Context, pattern string) error {
	_, err := kafkaTool(ctx, k.exec, k.addr, "", "kafka-topics", "--delete", "--if-exists", "--topic", pattern)
	return err
}
