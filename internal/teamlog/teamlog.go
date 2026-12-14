// Package teamlog is a node's copy of its team's signed log: the records on
// disk, the trust.State they build, and the rules for taking in records
// that arrive from other nodes. Laptops and machines both keep one.
//
// A [Log] wraps the trust package's file functions with a lock, so the
// node's sessions can read the state and add records at the same time.
// Records arrive in batches from peers or a control plane ([Log.Add]) or
// are made on this node ([Log.Append]). Either way each is checked by
// trust.State.Apply before it's written, so the file only ever holds a log
// that verifies. [Log.Changed] lets a goroutine wait for new records.
//
// A log that meets a record this build can't read (trust.ErrUpdate) stops
// there for good: it keeps serving what it has and refuses to write until
// displacer is updated. [Log.Blocked] says so.
package teamlog

import (
	"errors"
	"fmt"
	"sync"

	"displacer.sh/displacer/internal/trust"
)

// ErrGap means records arrived that start past this log's head: ask the
// sender for the ones after Head.
var ErrGap = errors.New("teamlog: records missing before these")

// ErrOtherTeam means records arrived for a team this log isn't.
var ErrOtherTeam = errors.New("teamlog: records of another team")

// Log is a team log on disk with its State. It is safe for concurrent use.
type Log struct {
	path string

	mu sync.Mutex
	// state is the result of records, which is the whole file up to any
	// record this build can't read. records[i] has seq i+1.
	state   *trust.State
	records []trust.Record
	// watch holds the channels Changed handed out, closed on the next add.
	watch []chan struct{}

	// stuck is set when the file holds records this build can't read (a
	// newer build wrote them). The log then takes nothing in and writes
	// nothing, since a write would put a second record at a seq the file
	// already has.
	stuck error
	// unread is the error for the last record that arrived and needs a
	// newer build (trust.ErrUpdate). Nothing after it can apply, as each
	// record names the hash of the one before.
	unread error
}

// Open loads the log at path; a missing file is an empty log. A log that
// doesn't verify is an error: nothing in it is trusted. A log with a
// record this build can't read opens with the records before it, and
// stays at that point (Blocked) until displacer is updated.
func Open(path string) (*Log, error) {
	st, recs, err := trust.LoadLog(path)
	if errors.Is(err, trust.ErrUpdate) {
		return &Log{path: path, state: st, records: recs, stuck: err}, nil
	}
	if err != nil {
		return nil, err
	}
	return &Log{path: path, state: st, records: recs}, nil
}

// Blocked says why the log can't go on past its head: a record this build
// can't read, which wraps trust.ErrUpdate and names the record's seq. It
// is nil while the log can take new records.
func (l *Log) Blocked() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stuck != nil {
		return l.stuck
	}
	var ue *trust.UpdateError
	if errors.As(l.unread, &ue) && ue.Seq == l.state.Next() {
		return l.unread
	}
	return nil
}

// State is a copy of the current state, the caller's to keep.
func (l *Log) State() *trust.State {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state.Clone()
}

// View calls f with the live state under the lock: for quick reads that
// shouldn't copy. f must not keep st or call back into l.
func (l *Log) View(f func(st *trust.State)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f(l.state)
}

// Head is the last record's seq and hash; (0, "") for an empty log.
func (l *Log) Head() (uint64, string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state.Head()
}

// Team is the team's ID, "" for an empty log.
func (l *Log) Team() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state.Team()
}

// Since returns up to limit records with seq greater than after, in order,
// or all of them when limit is 0 or less. It's how a node answers a peer
// that asks for the records after its head.
func (l *Log) Since(after uint64, limit int) []trust.Record {
	l.mu.Lock()
	defer l.mu.Unlock()
	if after >= uint64(len(l.records)) {
		return nil
	}
	out := l.records[after:]
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return append([]trust.Record(nil), out...)
}

// Add takes in records from another node, in order. Ones the log already
// has are skipped, but a different record at a seq it has is refused as a
// fork. The rest are applied and written one by one. The first that fails
// stops it, keeping those before. It returns the records newly added,
// along with the error if one stopped it. [ErrGap] means the first new
// record starts past the head, and [ErrOtherTeam] that a record is for
// another team. A record that needs a newer build wraps trust.ErrUpdate,
// and [Log.Blocked] reports it from then on.
func (l *Log) Add(recs []trust.Record) ([]trust.Record, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var added []trust.Record
	defer func() {
		if len(added) > 0 {
			l.notifyLocked()
		}
	}()
	for _, r := range recs {
		if team := l.state.Team(); team != "" && r.Team != team {
			return added, fmt.Errorf("%w: %s", ErrOtherTeam, r.Team)
		}
		head, _ := l.state.Head()
		switch {
		case r.Seq == 0:
			return added, fmt.Errorf("teamlog: record with seq 0")
		case r.Seq <= head:
			if have := l.records[r.Seq-1]; have.Hash() != r.Hash() {
				return added, fmt.Errorf("teamlog: record %d differs from the one this log has", r.Seq)
			}
			continue
		case l.stuck != nil:
			return added, l.stuck
		case r.Seq > head+1:
			return added, fmt.Errorf("%w: have %d, got %d", ErrGap, head, r.Seq)
		}
		if err := l.appendLocked(r); err != nil {
			return added, err
		}
		added = append(added, r)
	}
	return added, nil
}

// Append applies one record made on this node and writes it. It fails, and
// writes nothing, if the record doesn't apply to the head or the log is
// blocked.
func (l *Log) Append(r trust.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.appendLocked(r); err != nil {
		return err
	}
	l.notifyLocked()
	return nil
}

// appendLocked applies r to a copy of the state and, if it applies, writes
// it and keeps the copy. l.mu must be held.
func (l *Log) appendLocked(r trust.Record) error {
	if l.stuck != nil {
		return l.stuck
	}
	next := l.state.Clone()
	if err := next.Apply(r); err != nil {
		if errors.Is(err, trust.ErrUpdate) {
			l.unread = err
		}
		return err
	}
	if err := trust.AppendLog(l.path, r); err != nil {
		return err
	}
	l.state = next
	l.records = append(l.records, r)
	return nil
}

// Changed returns a channel that is closed the next time records are
// added by Add or Append. Wait on it, then call Changed again for the next
// change. A channel nobody waits on is dropped at the next change.
func (l *Log) Changed() <-chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	ch := make(chan struct{})
	l.watch = append(l.watch, ch)
	return ch
}

// notifyLocked closes every channel Changed handed out. l.mu must be held.
func (l *Log) notifyLocked() {
	for _, ch := range l.watch {
		close(ch)
	}
	l.watch = nil
}
