package daemon

import "sort"

// Watch hears a Notice after every read until stop is called. A watcher
// that falls behind gets the latest notice, with the changes it missed
// merged in.
func (n *Snapshot) Watch() (<-chan Notice, func()) {
	ch := make(chan Notice, 1)
	n.mu.Lock()
	n.watchers[ch] = struct{}{}
	n.mu.Unlock()
	n.ask()
	return ch, func() {
		n.mu.Lock()
		delete(n.watchers, ch)
		n.mu.Unlock()
	}
}

// notify tells every watcher about a read. A notice the watcher hasn't
// read yet is merged into the new one, so no change is lost.
func (n *Snapshot) notify(changed []string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	asOf := n.asOfLocked()
	for ch := range n.watchers {
		nt := Notice{Changed: changed, AsOf: asOf}
		select {
		case old := <-ch:
			nt.Changed = mergeNames(old.Changed, changed)
		default:
		}
		ch <- nt
	}
}

// mergeNames is a and b together, each name once, sorted.
func mergeNames(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range append(append([]string{}, a...), b...) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}
