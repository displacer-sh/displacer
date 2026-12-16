package dynamodb

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/datastore/datastoretest"
)

func TestEngine_Conformance(t *testing.T) {
	t.Parallel()
	datastoretest.Run(t, datastoretest.Case{
		Engine:    Engine{},
		Image:     "amazon/dynamodb-local:3.3.2",
		ClientEnv: []string{"AWS_ACCESS_KEY_ID=app", "AWS_SECRET_ACCESS_KEY=x", "AWS_REGION=eu-west-1"},
		Cmd:       []string{"-jar", "DynamoDBLocal.jar", "-dbPath", "."},
		Port:      8000,
		Seed: func(ctx context.Context, s datastore.Server, ref string) error {
			_, err := api(ctx, s, ref, "CreateTable",
				`{"TableName":"marker","AttributeDefinitions":[{"AttributeName":"id","AttributeType":"S"}],`+
					`"KeySchema":[{"AttributeName":"id","KeyType":"HASH"}],"BillingMode":"PAY_PER_REQUEST"}`)
			if err != nil {
				return err
			}
			_, err = api(ctx, s, ref, "PutItem", `{"TableName":"marker","Item":{"id":{"S":"1"}}}`)
			return err
		},
		Seen: func(ctx context.Context, s datastore.Server, ref string) (bool, error) {
			out, err := api(ctx, s, ref, "Scan", `{"TableName":"marker","Select":"COUNT"}`)
			if strings.Contains(out, "ResourceNotFoundException") {
				return false, nil
			}
			return strings.Contains(out, `"Count":1,`), err
		},
	})
}

// apiScript calls DynamoDB Local in the container as access key argv[1].
const apiScript = `
import sys, urllib.request, urllib.error
req = urllib.request.Request("http://127.0.0.1:8000/", data=sys.argv[3].encode(), headers={
    "X-Amz-Target": "DynamoDB_20120810." + sys.argv[2],
    "Content-Type": "application/x-amz-json-1.0",
    "Authorization": "AWS4-HMAC-SHA256 Credential=%s/20260101/us-east-1/dynamodb/aws4_request, SignedHeaders=host, Signature=0" % sys.argv[1]})
try:
    print(urllib.request.urlopen(req).read().decode())
except urllib.error.HTTPError as e:
    print(e.read().decode())
`

func api(ctx context.Context, s datastore.Server, key, target, body string) (string, error) {
	return s.Exec(ctx, []string{"python3", "-c", apiScript, key, target, body})
}

func TestOverlayName_Instances_ValidKeys(t *testing.T) {
	t.Parallel()
	e := Engine{}
	tests := []struct {
		base, instance, prefix string
	}{
		{"app", "feat-x", "appwtfeatx"},
		{"AKIALOCAL", "Feat/X_2", "AKIALOCALwtfeatx2"},
		{"app", "featx", "appwtfeatx"},
		{"app", strings.Repeat("long", 60), "appwtlonglong"},
	}
	seen := map[string]bool{}
	for _, tt := range tests {
		n := e.OverlayName(tt.base, tt.instance)
		if !strings.HasPrefix(n, tt.prefix) || len(n) > MaxKey || alnum(n) != strings.ToLower(n) {
			t.Errorf("OverlayName(%q, %q) = %q", tt.base, tt.instance, n)
		}
		if seen[n] {
			t.Errorf("OverlayName(%q, %q) = %q twice", tt.base, tt.instance, n)
		}
		seen[n] = true
		if !e.Owns(tt.base, n) {
			t.Errorf("Owns(%q, %q) = false", tt.base, n)
		}
	}
}

func TestOwns_Others_False(t *testing.T) {
	t.Parallel()
	e := Engine{}
	for _, name := range []string{"app", "appwt", "appwt1234567", "appwtfeatx1234567g", "appwtFeatx12345678", "other", "xappwtfeatx12345678"} {
		if e.Owns("app", name) {
			t.Errorf("Owns(app, %q) = true", name)
		}
	}
}

func TestDefaults_Environments_Config(t *testing.T) {
	t.Parallel()
	env := func(kv ...string) datastore.Env {
		return func(k string) string {
			for i := 0; i < len(kv); i += 2 {
				if kv[i] == k {
					return kv[i+1]
				}
			}
			return ""
		}
	}
	tests := []struct {
		name            string
		server, clients datastore.Env
		want            datastore.Config
	}{
		{"clients", env(), env("AWS_ACCESS_KEY_ID", "app", "AWS_SECRET_ACCESS_KEY", "s", "AWS_DEFAULT_REGION", "eu-west-1"),
			datastore.Config{Name: "app", Password: "s", Options: map[string]string{"region": "eu-west-1"}}},
		{"region over default", env(), env("AWS_ACCESS_KEY_ID", "app", "AWS_REGION", "us-west-2", "AWS_DEFAULT_REGION", "eu-west-1"),
			datastore.Config{Name: "app", Options: map[string]string{"region": "us-west-2"}}},
		{"server", env("AWS_ACCESS_KEY_ID", "srv"), env(), datastore.Config{Name: "srv"}},
		{"clients first", env("AWS_ACCESS_KEY_ID", "srv"), env("AWS_ACCESS_KEY_ID", "app"), datastore.Config{Name: "app"}},
	}
	for _, tt := range tests {
		got := (Engine{}).Defaults(tt.server, tt.clients)
		if got.Name != tt.want.Name || got.Password != tt.want.Password || !maps.Equal(got.Options, tt.want.Options) {
			t.Errorf("%s: Defaults = %+v, want %+v", tt.name, got, tt.want)
		}
	}
}

func TestHostEnv_Config_Lines(t *testing.T) {
	t.Parallel()
	tests := []struct {
		c    datastore.Config
		want []string
	}{
		{datastore.Config{Name: "app"}, []string{"AWS_ENDPOINT_URL_DYNAMODB=http://localhost:18000",
			"AWS_ACCESS_KEY_ID=appwtx", "AWS_SECRET_ACCESS_KEY=local", "AWS_REGION=us-east-1"}},
		{datastore.Config{Name: "app", Password: "s", Options: map[string]string{"region": "eu-west-1"}},
			[]string{"AWS_ENDPOINT_URL_DYNAMODB=http://localhost:18000",
				"AWS_ACCESS_KEY_ID=appwtx", "AWS_SECRET_ACCESS_KEY=s", "AWS_REGION=eu-west-1"}},
	}
	for _, tt := range tests {
		if got := (Engine{}).HostEnv(tt.c, 18000, "appwtx"); !slices.Equal(got, tt.want) {
			t.Errorf("HostEnv(%+v) = %v, want %v", tt.c, got, tt.want)
		}
	}
}

func TestRewrite_AnyValue_Untouched(t *testing.T) {
	t.Parallel()
	if v, ok := (Engine{}).Rewrite("http://dynamodb:8000/app", "app", "appwtx12345678"); ok || v != "http://dynamodb:8000/app" {
		t.Errorf("Rewrite = %q, %v", v, ok)
	}
}
