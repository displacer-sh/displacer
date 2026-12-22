package wire

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

// notOnLinks are wire types that never cross a link: the feature table
// and errors and notes a node builds for itself.
var notOnLinks = map[string]bool{"Feature": true, "FeatureError": true, "WindowError": true, "Dropped": true}

// sampleTypes is every message that crosses a link: a stream header and its
// answer, the handshake, and each RPC's params and result. A new message
// type goes here, or TestSampleTypes_EveryStructIsListed fails. The package
// doc says how the wire may change.
var sampleTypes = []any{
	Header{}, Response{}, Hello{}, HelloReply{}, Version{}, Compat{}, Intro{}, P2PParams{},
	ServiceSpec{}, VolumeOptions{}, SecretFile{}, Healthcheck{}, RunOptions{}, ProxySpec{}, Ref{}, ExecParams{}, ExecResult{},
	VolumesParams{}, VolumesInfo{}, VolumeState{}, VolumeParams{}, VolumeTransfer{},
	VolumeCopied{}, VolumeRename{}, ImageParams{}, ImageWarmed{}, BuildParams{},
	ContainerState{}, TeamInfo{}, SharedParams{}, SharedServer{},
	SharedDatabaseParams{}, DBStream{}, DBRestored{}, SharedDatabase{}, Caps{},
	MachineStats{}, WorkloadStats{}, Traffic{}, ForgetBuilds{}, ForgotBuilds{}, EnrollOffer{},
	TeamBaseParams{}, TeamBase{}, RepoTokenParams{}, RepoToken{}, RepoHead{},
	CtlInfoParams{}, CtlInfo{}, CtlTeamParams{}, CtlSyncParams{}, CtlRecords{},
	CtlAppendParams{}, CtlAppendResult{}, CtlCertParams{}, CtlEnrollParams{},
	CtlEnrollResult{}, CtlEnrollStatusParams{}, CtlEnrollStatus{}, CtlEnrollment{},
	CtlResolveParams{}, CtlInviteParams{}, CtlInvite{}, CtlEnvGetParams{},
	CtlEnvelope{}, CtlEnvPutParams{}, CtlAuditAddParams{}, CtlAuditListParams{},
	CtlAuditEntry{}, CtlBrowserKey{}, UpdateParams{}, UpdateResult{}, ReleaseStatus{}, Platform{},
	AgentLogsParams{}, LogRecord{}, LogAttr{}, HubNodeTokenParams{}, HubNodeToken{},
	HubStatus{}, HubNode{}, HubRelay{}, GitHubStatus{}, GitHubGrant{}, GitHubDelivery{},
	BenchParams{}, BenchResult{}, HostPortsParams{}, HostPorts{}, PathInfo{}, PathCandidate{}, NATInfo{},
	RunParams{}, RunOutput{}, SourceParams{}, SourceEntry{}, SourceWritten{},
}

func registry() map[string]reflect.Type {
	m := map[string]reflect.Type{}
	for _, v := range sampleTypes {
		t := reflect.TypeOf(v)
		m[t.Name()] = t
	}
	return m
}

var (
	timeType = reflect.TypeFor[time.Time]()
	rawType  = reflect.TypeFor[json.RawMessage]()
	marshal  = reflect.TypeFor[json.Marshaler]()
)

// sampleOf returns a value of t with every field set to something that is
// not its zero value, so a saved sample names every field the type has.
// The values depend only on field names, so a sample is stable.
func sampleOf(t reflect.Type) reflect.Value {
	v := reflect.New(t).Elem()
	fill(v, t.Name())
	return v
}

func fill(v reflect.Value, name string) {
	t := v.Type()
	switch {
	case t == timeType:
		v.Set(reflect.ValueOf(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)))
		return
	case t == rawType:
		v.Set(reflect.ValueOf(json.RawMessage(`{"sample":"` + name + `"}`)))
		return
	case t.Implements(marshal) || reflect.PointerTo(t).Implements(marshal):
		return // another package's own encoding: left to its owner
	}
	switch t.Kind() {
	case reflect.String:
		v.SetString("sample-" + name)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(7)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(7)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(1.5)
	case reflect.Pointer:
		v.Set(reflect.New(t.Elem()))
		fill(v.Elem(), name)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(t, 1, 1))
		fill(v.Index(0), name)
	case reflect.Map:
		v.Set(reflect.MakeMap(t))
		k, e := reflect.New(t.Key()).Elem(), reflect.New(t.Elem()).Elem()
		fill(k, "key")
		fill(e, name)
		v.SetMapIndex(k, e)
	case reflect.Struct:
		for i := range t.NumField() {
			f := t.Field(i)
			if f.IsExported() && jsonName(f) != "" {
				fill(v.Field(i), f.Name)
			}
		}
	}
}

// jsonName is the field's name on the wire, "" if it isn't on it.
func jsonName(f reflect.StructField) string {
	tag, ok := f.Tag.Lookup("json")
	if !ok {
		return f.Name
	}
	n, _, _ := strings.Cut(tag, ",")
	if n == "-" {
		return ""
	}
	if n == "" {
		return f.Name
	}
	return n
}

// Schema is what the wire rules guard: each message's JSON field names and
// their Go types, and the exported string constants (methods and ops).
type Schema struct {
	Types  map[string]map[string]string `json:"types"`
	Consts map[string]string            `json:"consts"`
}

func currentSchema(t *testing.T) Schema {
	t.Helper()
	s := Schema{Types: map[string]map[string]string{}, Consts: stringConsts(t)}
	for name, typ := range registry() {
		fields := map[string]string{}
		for i := range typ.NumField() {
			f := typ.Field(i)
			if f.IsExported() && jsonName(f) != "" {
				fields[jsonName(f)] = f.Type.String()
			}
		}
		s.Types[name] = fields
	}
	return s
}

// stringConsts reads the package's source for its exported string
// constants, which are the names of ops and methods.
func stringConsts(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	forEachDecl(t, func(d ast.Decl) {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			return
		}
		for _, sp := range g.Specs {
			vs := sp.(*ast.ValueSpec)
			for i, n := range vs.Names {
				if i >= len(vs.Values) || !n.IsExported() {
					continue
				}
				if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					out[n.Name] = strings.Trim(lit.Value, "\"")
				}
			}
		}
	})
	return out
}

func forEachDecl(t *testing.T, fn func(ast.Decl)) {
	t.Helper()
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, e := range files {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, e.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn(d)
		}
	}
}

func TestSampleTypes_EveryStructIsListed(t *testing.T) {
	t.Parallel()
	listed := registry()
	var missing []string
	forEachDecl(t, func(d ast.Decl) {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.TYPE {
			return
		}
		for _, sp := range g.Specs {
			ts := sp.(*ast.TypeSpec)
			if _, isStruct := ts.Type.(*ast.StructType); isStruct && ts.Name.IsExported() && listed[ts.Name.Name] == nil && !notOnLinks[ts.Name.Name] {
				missing = append(missing, ts.Name.Name)
			}
		}
	})
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("wire types with no saved samples: %s\nadd them to sampleTypes in samples_test.go", strings.Join(missing, ", "))
	}
}
