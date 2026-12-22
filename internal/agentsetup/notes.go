package agentsetup

import (
	"fmt"
	"path/filepath"
	"strings"
)

// The notes section sits between these markers, so it can be updated in
// place without touching the rest of the file.
const (
	beginMark = "<!-- displacer:begin -->"
	endMark   = "<!-- displacer:end -->"
)

// notesMD puts the section in a Markdown file, replacing an earlier one.
func notesMD(old []byte, rel string) []byte {
	project := "this repository's"
	if rel != "." {
		project = "`" + filepath.ToSlash(rel) + "/`'s"
	}
	section := beginMark + "\n" + fmt.Sprintf(notesBody, project) + endMark + "\n"
	s := string(old)
	if i := strings.Index(s, beginMark); i >= 0 {
		if j := strings.Index(s[i:], endMark); j >= 0 {
			end := i + j + len(endMark)
			if end < len(s) && s[end] == '\n' {
				end++
			}
			return []byte(s[:i] + section + s[end:])
		}
	}
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	if s != "" {
		s += "\n"
	}
	return []byte(s + section)
}

const notesBody = `## Services (displacer)

displacer runs %s compose services, here or on a server, at
addresses that never change. Its MCP tools are ` + "`displacer_*`" + `.

- Don't start your own database, cache or ` + "`docker compose up`" + `: they already run.
  Source the env file ` + "`displacer_status`" + ` names (` + "`<SERVICE>_URL`" + `,
  ` + "`<SERVICE>_PORT_<port>`" + `) before a dev server or tests.
- Say what you are about to do and let displacer shift things:
  ` + "`displacer_need`" + ` with edit, debug or loadtest before working on a service,
  ` + "`displacer_done`" + ` after.
- In a git worktree, give every call ` + "`directory`" + `, the path you work in, so it
  acts on your worktree and not the shared base. ` + "`displacer_sync`" + ` runs your
  branch's code.
- ` + "`displacer_advice`" + ` lists what displacer would move and why (data stores and
  heavy services off this machine, forks a worktree no longer needs);
  ` + "`displacer_apply`" + ` does it.
`
