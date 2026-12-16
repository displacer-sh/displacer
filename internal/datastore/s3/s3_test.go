package s3

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/datastore"
)

func TestOverlayName_Instances_ValidBuckets(t *testing.T) {
	t.Parallel()
	tests := []struct {
		base, instance, want string
	}{
		{"app", "feat-x", "app--feat-x"},
		{"app", "Feat/X_2", "app--feat-x-2"},
		{"my-bucket", "a", "my-bucket--a"},
		{"app", "fix/", ""},
		{"app", "-x-", ""},
		{"app", "///", ""},
		{"app", strings.Repeat("long-branch-", 10), ""},
	}
	for _, tt := range tests {
		got := names{}.OverlayName(tt.base, tt.instance)
		if tt.want != "" && !reflect.DeepEqual(got, tt.want) {
			t.Errorf("OverlayName(%q, %q) = %q, want %q", tt.base, tt.instance, got, tt.want)
		}
		if !validBucket(got) {
			t.Errorf("OverlayName(%q, %q) = %q: not a valid bucket name", tt.base, tt.instance, got)
		}
		if !(names{}).Owns(tt.base, got) {
			t.Errorf("Owns(%q, %q) = false for its own name", tt.base, got)
		}
	}
	if a, b := (names{}).OverlayName("app", "fix/"), (names{}).OverlayName("app", "fix-"); a == b {
		t.Errorf("fix/ and fix- share %q", a)
	}
}

// validBucket is S3's rule for new bucket names, less the dots.
func validBucket(n string) bool {
	if len(n) < 3 || len(n) > maxBucket || strings.HasPrefix(n, "-") || strings.HasSuffix(n, "-") {
		return false
	}
	return datastore.Safe(n, "-") == n
}

func TestOwns_Names_OnlyWorktreeBuckets(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		want bool
	}{
		{"app--feat-x", true},
		{"app", false},
		{"app-feat-x", false},
		{"app--kept-feat-x", true},
		{"app--feat-x-kept-1", false},
		{"other--feat-x", false},
		{"app---x", false},
		{"app--x-", false},
	}
	for _, tt := range tests {
		if got := (names{}).Owns("app", tt.name); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Owns(app, %q) = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestRewrite_Values_PointAtTheWorktreeBucket(t *testing.T) {
	t.Parallel()
	tests := []struct {
		value, want string
		ok          bool
	}{
		{"s3://app/uploads/a.png", "s3://app--x/uploads/a.png", true},
		{"s3://app", "s3://app--x", true},
		{"S3A://app/t/", "s3a://app--x/t/", true},
		{"s3://apple/k", "s3://apple/k", false},
		{"s3://other/app", "s3://other/app", false},
		{"http://minio:9000/app", "http://minio:9000/app", false},
		{"app", "app", false},
	}
	for _, tt := range tests {
		got, ok := names{}.Rewrite(tt.value, "app", "app--x")
		if got != tt.want || ok != tt.ok {
			t.Errorf("Rewrite(%q) = %q, %v; want %q, %v", tt.value, got, ok, tt.want, tt.ok)
		}
	}
}

func TestDefaults_Env_Config(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		e    datastore.Engine
		env  map[string]string
		want datastore.Config
	}{
		{"minio root", MinIO{}, map[string]string{"MINIO_ROOT_USER": "u", "MINIO_ROOT_PASSWORD": "p", "S3_BUCKET": "app"},
			datastore.Config{Name: "app", User: "u", Password: "p"}},
		{"minio old keys", MinIO{}, map[string]string{"MINIO_ACCESS_KEY": "u", "MINIO_SECRET_KEY": "p"},
			datastore.Config{User: "u", Password: "p"}},
		{"minio unset", MinIO{}, nil, datastore.Config{User: "minioadmin", Password: "minioadmin"}},
		{"bitnami buckets", MinIO{}, map[string]string{"MINIO_DEFAULT_BUCKETS": "media:download, logs", "BUCKET": "x"},
			datastore.Config{Name: "media", User: "minioadmin", Password: "minioadmin"}},
		{"garage default bucket", Garage{}, map[string]string{"GARAGE_DEFAULT_ACCESS_KEY": "GK1", "GARAGE_DEFAULT_SECRET_KEY": "s", "GARAGE_DEFAULT_BUCKET": "app"},
			datastore.Config{Name: "app", User: "GK1", Password: "s"}},
		{"seaweedfs anonymous", SeaweedFS{}, map[string]string{"S3_BUCKET": "a,b"}, datastore.Config{Name: "a"}},
		{"rustfs unset", RustFS{}, map[string]string{"BUCKET_NAME": "app"},
			datastore.Config{Name: "app", User: "rustfsadmin", Password: "rustfsadmin"}},
	}
	for _, tt := range tests {
		if got := tt.e.Defaults(func(k string) string { return tt.env[k] }, nil); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: Defaults = %+v, want %+v", tt.name, got, tt.want)
		}
	}
}

func TestDefaults_ClientBucket_UsedWhenServerNamesNone(t *testing.T) {
	t.Parallel()
	server := func(k string) string { return map[string]string{"MINIO_ROOT_USER": "u", "MINIO_ROOT_PASSWORD": "p"}[k] }
	clients := func(k string) string { return map[string]string{"AWS_BUCKET": "media,x"}[k] }
	want := datastore.Config{Name: "media", User: "u", Password: "p"}
	if got := (MinIO{}).Defaults(server, clients); !reflect.DeepEqual(got, want) {
		t.Errorf("Defaults = %+v, want %+v", got, want)
	}
	named := func(k string) string { return map[string]string{"S3_BUCKET": "own"}[k] }
	if got := (MinIO{}).Defaults(named, clients); got.Name != "own" {
		t.Errorf("Defaults with a server bucket = %q, want own", got.Name)
	}
}

func TestHostEnv_Port_EndpointAndBucket(t *testing.T) {
	t.Parallel()
	got := (names{}).HostEnv(datastore.Config{}, 19000, "app--x")
	want := []string{"AWS_ENDPOINT_URL_S3=http://localhost:19000", "S3_BUCKET=app--x"}
	if !slices.Equal(got, want) {
		t.Errorf("HostEnv = %v, want %v", got, want)
	}
}
