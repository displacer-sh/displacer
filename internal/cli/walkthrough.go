package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"

	"github.com/charmbracelet/huh"
	"golang.org/x/term"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/defaults"
)

// placementPlan is what choosing a project's defaults starts from: the
// team's machines, what "remote" means, the user's roles and a suggestion
// for each service.
type placementPlan struct {
	proj       *compose.Project
	baseDir    string   // where the user's roles live (the base checkout)
	agents     []string // the team's machines, sorted
	remote     string   // the machine "remote" means; "" if none
	pickRemote bool     // several machines and none named: ask which
	roles      defaults.Roles
	file       *defaults.File // the existing .displacer.yaml, if any
	suggest    map[string]defaults.Suggestion
}

// newPlan works out what "remote" means the way the daemon will (the flag,
// x-displacer.remote, the user's roles, the only team machine) and suggests
// each service's placement: the file's if it has one, else the inference.
func (e *env) newPlan(ctx context.Context, proj *compose.Project, baseDir, remoteRef string) (*placementPlan, error) {
	p := &placementPlan{proj: proj, baseDir: baseDir}
	var err error
	if p.file, err = defaults.Load(proj.Dir); err != nil {
		return nil, err
	}
	if p.roles, err = defaults.LoadRoles(baseDir); err != nil {
		return nil, err
	}
	if p.agents, err = e.machineNames(ctx); err != nil {
		return nil, err
	}
	ref := firstOf(remoteRef, proj.Remote, p.roles[defaults.Remote])
	switch {
	case ref != "":
		if p.remote, err = e.findMachine(ctx, ref); err != nil {
			return nil, err
		}
	case len(p.agents) == 1:
		p.remote = p.agents[0]
	case len(p.agents) > 1:
		p.pickRemote = true
	}
	p.infer()
	return p, nil
}

// infer (re)computes the suggestions for the current remote. The file is
// committed, so it says where services belong for the team, not what this
// machine can do today: a data store is "remote" even with no machine
// in the team, and runs here until one is (as `remote` with nothing to
// name does).
func (p *placementPlan) infer() {
	p.suggest = defaults.Infer(p.proj, true)
	if p.remote == "" {
		for svc, s := range p.suggest {
			if s.Placement == defaults.Remote && s.Source == defaults.FromInferred {
				s.Reason += "; runs here until you add a machine (`displacer machine add`)"
				p.suggest[svc] = s
			}
		}
	}
	if p.file == nil {
		return
	}
	for svc, v := range p.file.Services {
		if _, ok := p.suggest[svc]; ok {
			p.suggest[svc] = defaults.Suggestion{Placement: v, Source: defaults.FromFile, Reason: "in " + defaults.FileName}
		}
	}
}

// result is the defaults file the plan's suggestions make.
func (p *placementPlan) result() *defaults.File {
	f := &defaults.File{Services: map[string]string{}}
	for svc, s := range p.suggest {
		f.Services[svc] = s.Placement
	}
	return f
}

// save writes .displacer.yaml, and the user's roles when "remote" was picked.
func (p *placementPlan) save() error {
	if p.remote != "" && p.pickRemote {
		p.roles[defaults.Remote] = p.remote
		if err := defaults.SaveRoles(p.baseDir, p.roles); err != nil {
			return err
		}
	}
	return defaults.Write(p.proj.Dir, p.result())
}

// print prints the suggestions as a table, with what remote means.
func (p *placementPlan) print() error {
	remote := p.remote
	if remote == "" {
		remote = "none"
	}
	fmt.Printf("Where %s's services run by default (remote: %s):\n\n", p.proj.Name, remote)
	t := newTable("SERVICE", "SUGGESTED", "WHY")
	for _, svc := range p.proj.SortedNames() {
		s := p.suggest[svc]
		t.row(svc, s.Placement, s.Reason)
	}
	if err := t.flush(); err != nil {
		return err
	}
	fmt.Println()
	return nil
}

// interactive reports whether a person is at the terminal to answer.
func interactive() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

// walkthrough shows the suggestions and lets the user accept them all or
// change some, then writes .displacer.yaml. Interactive callers only.
func (p *placementPlan) walkthrough() error {
	if p.pickRemote {
		opts := []huh.Option[string]{}
		for _, a := range p.agents {
			opts = append(opts, huh.NewOption(a, a))
		}
		opts = append(opts, huh.NewOption("none for now: run everything on this machine", ""))
		err := huh.NewSelect[string]().
			Title(`Your team has several machines. Which one is "remote" for this project?`).
			Description("Saved for you only, in .displacer/roles.json.").
			Options(opts...).Value(&p.remote).Run()
		if err != nil {
			return err
		}
		p.infer()
	}
	if err := p.print(); err != nil {
		return err
	}
	accept := true
	err := huh.NewConfirm().Title("Use these placements?").
		Affirmative("Accept all").Negative("Change some").Value(&accept).Run()
	if err != nil {
		return err
	}
	if !accept {
		if err := p.change(); err != nil {
			return err
		}
	}
	if err := p.save(); err != nil {
		return err
	}
	fmt.Printf("Wrote %s; commit it so teammates start from the same defaults.\n\n", defaults.FileName)
	return nil
}

// change asks for each service's placement, starting from the suggestion.
func (p *placementPlan) change() error {
	var fields []huh.Field
	values := map[string]*string{}
	for _, svc := range p.proj.SortedNames() {
		v := p.suggest[svc].Placement
		values[svc] = &v
		fields = append(fields, huh.NewSelect[string]().Title(svc).
			Description(p.suggest[svc].Reason).Options(p.options(svc)...).Value(&v))
	}
	if err := huh.NewForm(huh.NewGroup(fields...)).Run(); err != nil {
		return err
	}
	for svc, v := range values {
		if *v != p.suggest[svc].Placement {
			p.suggest[svc] = defaults.Suggestion{Placement: *v, Source: defaults.FromFile, Reason: "chosen"}
		}
	}
	return nil
}

// options are the placements offered for svc: local, remote, and roles:
// those already in use, and each other team machine's name.
func (p *placementPlan) options(svc string) []huh.Option[string] {
	remote := "remote (no server here yet)"
	if p.remote != "" {
		remote = "remote (" + p.remote + ")"
	}
	opts := []huh.Option[string]{huh.NewOption("local (this machine)", defaults.Local), huh.NewOption(remote, defaults.Remote)}
	seen := map[string]bool{defaults.Local: true, defaults.Remote: true}
	add := func(role, label string) {
		if !seen[role] && defaults.ValidName(role) {
			seen[role] = true
			opts = append(opts, huh.NewOption(label, role))
		}
	}
	add(p.suggest[svc].Placement, p.suggest[svc].Placement+" (role)")
	for _, s := range p.suggest {
		add(s.Placement, s.Placement+" (role)")
	}
	for r, a := range p.roles {
		add(r, r+" (role: "+a+")")
	}
	for _, a := range p.agents {
		if a != p.remote {
			add(a, a+" (role: your machine "+a+")")
		}
	}
	return opts
}

// errNotInteractive is init without a terminal and without --yes.
var errNotInteractive = errors.New("not a terminal: run `displacer init --yes` to save the inferred placements, or write " + defaults.FileName + " by hand")

// firstOf is the first of s that isn't empty, or "".
func firstOf(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// sortedRoles is the roles r maps, sorted.
func sortedRoles(r defaults.Roles) []string {
	out := make([]string, 0, len(r))
	for k := range r {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
