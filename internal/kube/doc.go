// Package kube implements engine.Engine on a Kubernetes cluster. The
// displacer agent runs in the cluster, and one node is the whole cluster.
//
//   - A scope is a namespace (displacer-<scope>-<hash>) that the agent
//     makes. It's held to Pod Security's baseline, and a NetworkPolicy lets
//     in only its own pods and the agent.
//
//   - A workload is a one-replica Deployment with the Recreate strategy.
//     Stop scales it to zero, which is how idle sleep works here. A job is
//     a Job, suspended until Start.
//
//   - A workload's aliases are headless Services in its namespace that
//     select its pod. The name resolves to the pod with every port open, as
//     a Docker network alias does. A stand-in and the real workload trade
//     places by moving the selector.
//
//   - A stand-in is a socat Deployment running engine.StandInScript. Its
//     alias Service selects it, and it forwards to the agent's pod.
//
//   - A named volume is a PersistentVolumeClaim in the namespace. A helper
//     pod that mounts it copies it in and out as tar over exec, in the same
//     archive form as Docker's, so volumes move between engines.
//
//   - A built image goes to a registry. BuildKit builds and pushes it, and
//     a workload runs it by digest. The engine's own registry is pruned of
//     builds no workload runs. Team registries keep what any cluster runs
//     through keep tags, and builds a newer push replaced are deleted later.
//
// The kubelet pulls every other image from its registry, with a pull
// secret when the image needs a login. Bind mounts aren't supported (see
// [Engine.Caps]), and neither are shared team servers ([Engine.Join]).
//
// Displacer's names and labels don't all fit Kubernetes' rules, so every
// object gets a Kubernetes-safe name with a hash of displacer's name, and
// its exact labels are kept in an annotation.
package kube
