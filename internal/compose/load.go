package compose

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/compose-spec/compose-go/v2/cli"
	"github.com/compose-spec/compose-go/v2/consts"
	"github.com/compose-spec/compose-go/v2/types"
)

// extKey is the compose extension displacer reads, at project and service level.
const extKey = "x-displacer"

// projectExt is the project-level x-displacer extension.
type projectExt struct {
	Remote string `mapstructure:"remote"`
}

// serviceExt is a service's x-displacer extension, as written in the file.
type serviceExt struct {
	Placement string       `mapstructure:"placement"`
	HTTPPort  any          `mapstructure:"http_port"` // a container port, or "none"
	Database  *databaseExt `mapstructure:"database"`
	Fork      string       `mapstructure:"fork"`
	Volumes   string       `mapstructure:"volumes"` // move (default) or fresh
	Sleep     string       `mapstructure:"sleep"`   // never, or "" to sleep when idle
	Icon      string       `mapstructure:"icon"`    // the UI mark: a Simple Icons slug or a category
	Migrate   []string     `mapstructure:"migrate"` // a command run in it when a team base moves
	Sync      *bool        `mapstructure:"sync"`    // false keeps its bind mounts of source as they are
}

// Load reads a compose file with compose-go and converts it. Interpolation
// uses the process environment and the .env file beside the compose file;
// COMPOSE_PROFILES selects profiles. It reads only local files: no Docker
// and no network.
func Load(path string) (*Project, error) {
	return loadWith(path, nil)
}

// LoadEnv is Load with env, and the .env file beside the compose file if
// one is committed, as the only interpolation variables: never the
// process's environment. A team base on an agent loads main's compose
// file this way, with the team's secrets as env, so nothing of the
// agent's own environment (its hub token) can reach a container.
func LoadEnv(path string, env map[string]string) (*Project, error) {
	if env == nil {
		env = map[string]string{}
	}
	return loadWith(path, env)
}

// loadWith is Load and LoadEnv: a nil env interpolates from the process's
// environment, a non-nil one from env alone.
func loadWith(path string, env map[string]string) (*Project, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("compose file path: %w", err)
	}
	dir := filepath.Dir(path)
	cp, err := loadProject(context.Background(), path, dir, env)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(cp.Services) == 0 {
		return nil, fmt.Errorf("%s: no services", path)
	}

	p := &Project{Name: cp.Name, Dir: dir, File: path, Services: map[string]*Service{}}
	var pe projectExt
	if err := getExt(cp.Extensions, &pe); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	p.Remote = pe.Remote

	for name, sc := range cp.Services {
		s, err := convert(sc, cp)
		if err != nil {
			return nil, fmt.Errorf("service %s: %w", name, err)
		}
		p.Services[name] = s
	}
	if err := checkAliases(p); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for _, s := range p.Services {
		for _, d := range s.DependsOn {
			if p.Services[d] == nil {
				return nil, fmt.Errorf("service %s: depends_on unknown service %q", s.Name, d)
			}
		}
	}
	sizes, caches, err := volumeExts(cp.Volumes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	applyVolumeExts(p, sizes, caches)
	applyVolumeDefs(p, cp)
	markJobs(p, cp)
	keepJobVolumes(p, cp)
	if err := resolveDatabases(p); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := checkNetworkOf(p); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	applyReplicas(p)
	markSources(p)
	return p, nil
}

// loadProject runs compose-go's loader on one file. The project name is
// displacer's identity for the instance (container labels, state), so it
// comes only from the file's name: or its directory. A COMPOSE_PROJECT_NAME
// that happens to be set in the environment is ignored. ${PWD} is the
// compose file's directory, as it is when someone runs docker compose
// there: the daemon loads a project from wherever it started, and the
// project's directory is the only answer that holds wherever it loads.
func loadProject(ctx context.Context, path, dir string, env map[string]string) (*types.Project, error) {
	withEnv := cli.WithOsEnv
	if env != nil {
		list := make([]string, 0, len(env))
		for k, v := range env {
			list = append(list, k+"="+v)
		}
		withEnv = cli.WithEnv(list)
	}
	opts, err := cli.NewProjectOptions([]string{path},
		cli.WithWorkingDirectory(dir),
		withEnv,
		cli.WithEnvFiles(),
		cli.WithDotEnv,
		cli.WithDefaultProfiles(),
	)
	if err != nil {
		return nil, err
	}
	delete(opts.Environment, consts.ComposeProjectName)
	opts.Environment["PWD"] = dir
	return opts.LoadProject(ctx)
}
