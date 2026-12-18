package wire

import "context"

// replicaKey keys the replica a dial asks for in a context.
type replicaKey struct{}

// WithReplica is ctx asking a dial for replica n of a service, from 1
// (Header.Replica). A route for one replica's host port sets it, and the
// dial carries it through a tunnel to the node that runs the service.
// n < 1 asks for none in particular.
func WithReplica(ctx context.Context, n int) context.Context {
	if n < 1 {
		return ctx
	}
	return context.WithValue(ctx, replicaKey{}, n)
}

// ReplicaOf is the replica ctx asks a dial for, or 0 for whichever is
// ready next.
func ReplicaOf(ctx context.Context) int {
	n, _ := ctx.Value(replicaKey{}).(int)
	return n
}
