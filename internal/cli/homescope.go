package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"displacer.sh/displacer/internal/daemon"
)

// errCanceled is the person saying no at a prompt.
var errCanceled = errors.New("canceled: nothing moved")

// homeScope picks which of a project's instances go offline: the scope
// flag when it's given, else the one choice there is, else the person's
// answer to a prompt listing what each choice would bring here. Without
// a terminal to ask at, it fails with the choices.
func homeScope(ctx context.Context, cl *daemon.Client, id, flag string) (string, error) {
	if flag != "" {
		return flag, nil
	}
	plan, err := cl.HomePlan(ctx, id)
	if err != nil {
		return "", err
	}
	if !plan.Ask {
		if len(plan.Choices) > 0 {
			fmt.Printf("this brings %s\n", plan.Choices[0].Cost)
		}
		return "", nil
	}
	if !interactive() {
		return "", fmt.Errorf("%s has worktrees running forks of their own; choose what comes here with --scope:\n%s",
			plan.Project, choiceList(plan))
	}
	return askScope(os.Stdin, plan)
}

// choiceList is a plan's choices, one per line, numbered.
func choiceList(plan daemon.HomePlan) string {
	var b strings.Builder
	for i, c := range plan.Choices {
		fmt.Fprintf(&b, "  %d. %-9s %s: %s\n", i+1, c.Scope, c.Label, c.Cost)
	}
	return strings.TrimRight(b.String(), "\n")
}

// askScope puts the plan's choices to the person and reads a number or a
// scope's name. An empty answer, or none, cancels.
func askScope(in io.Reader, plan daemon.HomePlan) (string, error) {
	fmt.Printf("%s has worktrees running forks of their own. What should come to this machine?\n%s\n",
		plan.Project, choiceList(plan))
	fmt.Printf("choose 1-%d (empty to cancel): ", len(plan.Choices))
	line, err := bufio.NewReader(in).ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	if a == "" {
		if err != nil {
			fmt.Println()
		}
		return "", errCanceled
	}
	if n, nerr := strconv.Atoi(a); nerr == nil && n >= 1 && n <= len(plan.Choices) {
		return plan.Choices[n-1].Scope, nil
	}
	for _, c := range plan.Choices {
		if c.Scope == a {
			return c.Scope, nil
		}
	}
	return "", fmt.Errorf("%q isn't one of the choices", a)
}
