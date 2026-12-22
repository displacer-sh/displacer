package sourcefs

import (
	"archive/tar"
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Program is the helper's name in the helper image, on its PATH.
const Program = "displacer-source"

// Request is what an action reads as the first line of its stdin, as
// JSON. put's tar archive follows it.
type Request struct {
	Delete []string `json:"delete,omitempty"` // put removes these after the archive
	Skip   []string `json:"skip,omitempty"`   // directory names list leaves out
	Paths  []string `json:"paths,omitempty"`  // files get sends
}

// Args is the command line that runs action on the copy at root, with
// extra arguments.
func Args(root, action string, extra ...string) []string {
	return append([]string{Program, root, action}, extra...)
}

// Helper is displacer-source. MarkDir is where actions mark themselves
// running, for idle: the helper's /tmp.
type Helper struct {
	MarkDir string
}

// Main is displacer-source: `displacer-source ROOT ACTION [ARGS]`.
//
//   - put: writes the archive after the request into the copy as the
//     owner of its top directory, then removes Delete. Prints
//     Written as JSON.
//   - list: prints an Entry per file, as JSON lines.
//   - get: prints a tar archive of Paths.
//   - own UID GID: gives the copy to UID and GID (Own).
//   - own-from FILE: gives the copy to the uid and gid whoami wrote in FILE.
//   - whoami [FILE]: prints the uid and gid it runs as, or writes them to
//     FILE, for a node to learn the user an image runs as. It takes no
//     ROOT and reads no request.
//   - idle MINUTES: waits until no action has run for MINUTES, then
//     exits: a helper's main process.
func (h Helper) Main(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) >= 1 && args[0] == "whoami" {
		return whoami(args[1:], stdout, stderr)
	}
	if len(args) < 2 {
		_, _ = fmt.Fprintln(stderr, "usage: displacer-source ROOT put|list|get|own UID GID|idle MINUTES")
		return 2
	}
	dir, action := args[0], args[1]
	if action == "idle" {
		return h.idle(args[2:], stderr)
	}
	done := h.busy()
	defer done()
	if err := run(dir, action, args[2:], stdin, stdout); err != nil {
		_, _ = fmt.Fprintln(stderr, "displacer-source:", err)
		return 1
	}
	return 0
}

func run(dir, action string, args []string, stdin io.Reader, stdout io.Writer) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	switch action {
	case "own":
		if len(args) != 2 {
			return errors.New("own needs a uid and a gid")
		}
		return ownAs(root, args[0], args[1])
	case "own-from":
		if len(args) != 1 {
			return errors.New("own-from needs the file whoami wrote")
		}
		b, err := os.ReadFile(args[0])
		if err != nil {
			return err
		}
		ids := strings.Fields(string(b))
		if len(ids) != 2 {
			return fmt.Errorf("%s doesn't hold a uid and a gid", args[0])
		}
		return ownAs(root, ids[0], ids[1])
	}
	in := bufio.NewReader(stdin)
	line, err := in.ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	var req Request
	if err := json.Unmarshal(line, &req); err != nil {
		return fmt.Errorf("request: %w", err)
	}
	out := bufio.NewWriterSize(stdout, 64<<10)
	switch action {
	case "put":
		err = put(root, in, req.Delete, out)
	case "list":
		enc := json.NewEncoder(out)
		err = List(root, req.Skip, func(e Entry) error { return enc.Encode(e) })
	case "get":
		tw := tar.NewWriter(out)
		if err = Tar(root, req.Paths, tw); err == nil {
			err = tw.Close()
		}
	default:
		return fmt.Errorf("unknown action %q", action)
	}
	if ferr := out.Flush(); err == nil {
		err = ferr
	}
	return err
}

// ownAs gives root to uid and gid, given as numbers.
func ownAs(root *os.Root, uid, gid string) error {
	u, err1 := strconv.Atoi(uid)
	g, err2 := strconv.Atoi(gid)
	if err1 != nil || err2 != nil || u < 0 || g < 0 {
		return fmt.Errorf("own %s %s: not a uid and gid", uid, gid)
	}
	return Own(root, u, g)
}

// whoami prints the uid and gid it runs as, or writes them to args[0].
func whoami(args []string, stdout, stderr io.Writer) int {
	ids := fmt.Sprintf("%d %d\n", os.Getuid(), os.Getgid())
	if len(args) == 0 {
		_, _ = io.WriteString(stdout, ids)
		return 0
	}
	if err := os.WriteFile(args[0], []byte(ids), 0o644); err != nil {
		_, _ = fmt.Fprintln(stderr, "displacer-source:", err)
		return 1
	}
	return 0
}

// put writes archive into root as its top directory's owner, then
// removes del.
func put(root *os.Root, archive io.Reader, del []string, out io.Writer) error {
	uid, gid, err := Owner(root)
	if err != nil {
		return err
	}
	res, err := Write(root, tar.NewReader(archive), uid, gid)
	if err != nil {
		return err
	}
	if _, err := io.Copy(io.Discard, archive); err != nil {
		return err
	}
	if res.Deleted, err = Delete(root, del); err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(res)
}
