package team

import "strings"

// DropMember forgets owner's role on server k. Call it once the role is
// gone from the server itself.
func (st *Store) DropMember(k Key, owner string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	srv := st.s.Servers[k.String()]
	if srv == nil || srv.Members[owner] == nil {
		return nil
	}
	delete(srv.Members, owner)
	return st.save()
}

// Forget drops any shared server or team base binding of owner's
// projects still here, and reports how many went. Their roles on servers
// stay until [Store.DropMember], so a server that couldn't be reached
// still lists them and a later purge finds them.
func (st *Store) Forget(owner string) (int, error) {
	if owner == "" {
		return 0, nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	n := 0
	for b := range st.s.Bindings {
		if strings.HasPrefix(b, owner+".") {
			delete(st.s.Bindings, b)
			n++
		}
	}
	for scoped := range st.s.BaseBindings {
		if strings.HasPrefix(scoped, owner+".") {
			delete(st.s.BaseBindings, scoped)
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, st.save()
}
