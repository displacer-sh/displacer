package kafka

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"displacer.sh/displacer/internal/datastore"
)

// rpk is the broker as Redpanda's rpk sees it. rpk is told the
// bootstrap address.
type rpk struct {
	exec datastore.Exec
	addr string
}

func (r rpk) run(ctx context.Context, args ...string) (string, error) {
	return r.exec(ctx, append([]string{"rpk", "-X", "brokers=" + r.addr}, args...))
}

func (r rpk) ready(ctx context.Context) error {
	_, err := r.run(ctx, "topic", "list", "-r", "^$")
	return err
}

func (r rpk) topics(ctx context.Context, pattern string) ([]string, error) {
	out, err := r.run(ctx, "topic", "list", "-r", "--format", "json", pattern)
	if err != nil {
		return nil, err
	}
	var list []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return nil, fmt.Errorf("rpk topic list: %w", err)
	}
	names := make([]string, len(list))
	for i, t := range list {
		names[i] = t.Name
	}
	return names, nil
}

// rpkDescribe is one topic in `rpk topic describe --format json`.
type rpkDescribe struct {
	Summary struct {
		Name       string `json:"name"`
		Partitions int    `json:"partitions"`
		Replicas   int    `json:"replicas"`
		Error      string `json:"error"`
	} `json:"summary"`
	Configs []struct {
		Key    string `json:"key"`
		Value  string `json:"value"`
		Source string `json:"source"`
	} `json:"configs"`
}

// describe describes one topic at a time: each lists every config with
// its default, which would soon fill Exec's output for many at once.
func (r rpk) describe(ctx context.Context, pattern string) ([]topic, error) {
	names, err := r.topics(ctx, pattern)
	if err != nil {
		return nil, err
	}
	var ts []topic
	for _, n := range names {
		out, err := r.run(ctx, "topic", "describe", n, "--print-summary", "--print-configs", "--format", "json")
		if err != nil {
			return nil, err
		}
		var ds []rpkDescribe
		if err := json.Unmarshal([]byte(out), &ds); err != nil {
			return nil, fmt.Errorf("rpk topic describe %s: %w", n, err)
		}
		for _, d := range ds {
			if d.Summary.Error != "" {
				return nil, fmt.Errorf("rpk topic describe %s: %s", n, d.Summary.Error)
			}
			t := topic{Name: d.Summary.Name, Partitions: d.Summary.Partitions, Replicas: d.Summary.Replicas}
			for _, c := range d.Configs {
				if c.Source == "DYNAMIC_TOPIC_CONFIG" {
					t.Configs = append(t.Configs, c.Key+"="+c.Value)
				}
			}
			ts = append(ts, t)
		}
	}
	return ts, nil
}

func (r rpk) create(ctx context.Context, t topic) error {
	args := []string{"topic", "create", t.Name, "-p", strconv.Itoa(t.Partitions), "-r", strconv.Itoa(t.Replicas)}
	for _, c := range t.Configs {
		args = append(args, "-c", c)
	}
	if _, err := r.run(ctx, args...); err != nil {
		// rpk fails on a topic that exists, and says so on stdout.
		if have, lerr := r.topics(ctx, `\Q`+t.Name+`\E`); lerr == nil && len(have) == 1 {
			return nil
		}
		return err
	}
	return nil
}

func (r rpk) remove(ctx context.Context, pattern string) error {
	_, err := r.run(ctx, "topic", "delete", "-r", pattern)
	return err
}
