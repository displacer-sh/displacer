// Package engine is the seam between a node and what runs its containers.
//
// A node (package node) keeps everything that's displacer's own: owners,
// proxies' listeners and targets, idle sleep, limits, warming, volume
// tickets and the RPCs. An [Engine] does the rest in its own terms. Package
// dockerengine runs containers on one Docker engine, and package kube runs
// pods in the Kubernetes cluster the agent lives in.
//
// The words are displacer's, not Docker's:
//
//   - A workload is the running unit of one service, job or shared server.
//     It's a container on Docker and a Deployment's pod on Kubernetes.
//   - A scope is where one instance's workloads find each other by name.
//     It's a Docker network or a Kubernetes namespace.
//   - A stand-in holds a service's name and ports in a scope while the
//     service runs elsewhere. It sends each connection to a listener the
//     node holds. On Docker it's a socat container, and on Kubernetes it's
//     a socat Deployment behind the service's name.
//
// Everything is found by label ([Workloads.List], [Scopes.ListScopes]), so
// the engine itself is the state. The labels carry a schema version
// ([LabelSchema]) so a build can tell what an older or newer one made.
//
// Volumes move between engines as tar archives whose entries sit under
// [VolumeRoot]. [CheckVolumeArchive] is the one check every engine runs on
// an archive before it writes anything.
package engine
