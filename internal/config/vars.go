package config

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// Var is one variable Config reads, with what a Config holds for it.
type Var struct {
	// Name is the variable, such as DISPLACER_IDLE_SLEEP.
	Name string
	// Value is the value as the env file would write it. Empty means unset
	// or none.
	Value string
}

// Vars lists every variable in c's struct tags, in the order the struct
// declares them, each with c's value written as the env file takes it
// (durations as 5m, sizes as 64MB). Settings generates its form from it, so
// a variable added to Config shows up without a second list.
func Vars(c Config) []Var {
	var out []Var
	collectVars(reflect.ValueOf(c), &out)
	return out
}

// DefaultVars is Vars of the Config a daemon with no settings would load.
// It ignores Load's error: a default that fails a check on this machine
// still has a value to show.
func DefaultVars() []Var {
	c, _ := Load(map[string]string{})
	return Vars(c)
}

// collectVars appends a Var for each tagged field of v, descending into
// untagged struct fields.
func collectVars(v reflect.Value, out *[]Var) {
	t := v.Type()
	for i := range t.NumField() {
		f, fv := t.Field(i), v.Field(i)
		name := f.Tag.Get("env")
		if name == "" {
			if f.Type.Kind() == reflect.Struct {
				collectVars(fv, out)
			}
			continue
		}
		*out = append(*out, Var{Name: name, Value: varText(fv)})
	}
}

// varText writes a field the way the env file reads it back. Durations and
// sizes get their short forms, and a fmt.Stringer such as slog.Level writes
// itself.
func varText(v reflect.Value) string {
	switch x := v.Interface().(type) {
	case time.Duration:
		return shortDuration(x)
	case ByteSize:
		return ByteText(int64(x))
	case fmt.Stringer:
		return x.String()
	}
	switch v.Kind() {
	case reflect.String:
		return v.String()
	case reflect.Bool:
		return strconv.FormatBool(v.Bool())
	case reflect.Int, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10)
	case reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'f', -1, 64)
	case reflect.Slice:
		parts := make([]string, v.Len())
		for i := range parts {
			parts[i] = fmt.Sprint(v.Index(i).Interface())
		}
		return strings.Join(parts, ",")
	}
	return fmt.Sprint(v.Interface())
}

// shortDuration is a duration as one would write it: 3s, 5m, 1h30m, not
// 5m0s; zero is "0".
func shortDuration(d time.Duration) string {
	if d == 0 {
		return "0"
	}
	s := d.String()
	for _, z := range []string{"m0s", "h0m"} {
		if len(s) > len(z) && strings.HasSuffix(s, z) {
			s = s[:len(s)-len(z)+1]
		}
	}
	return s
}

// ByteText is a byte count as the env file takes it: 64MB, 20GB.
func ByteText(n int64) string {
	for _, u := range []struct {
		s string
		n int64
	}{{"TB", 1 << 40}, {"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}} {
		if n >= u.n && n%u.n == 0 {
			return strconv.FormatInt(n/u.n, 10) + u.s
		}
	}
	return strconv.FormatInt(n, 10)
}
