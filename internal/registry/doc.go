// Package registry finds the credentials that pull an image from a
// private registry, and checks that someone's credentials still reach an
// image a shared engine already has.
//
// A [Login] comes from one of three places, and displacer never moves one
// from a laptop to a server:
//
//   - A docker config directory ([DockerConfig]), read the way the docker
//     CLI reads it. It's the laptop's own, or one an operator gives an
//     agent with DISPLACER_REGISTRY_CONFIG.
//   - A team's registry environment ([TeamLogin]), sealed to the machines
//     that pull with it and opened by the machine.
//   - Nothing, for an anonymous pull.
//
// The node picks one login per pull and sends it to the engine as Docker's
// X-Registry-Auth header ([Login.Header]). Before a shared engine lets
// someone use a private image it already has, it asks the registry whether
// their login still reaches it ([Login.Check]).
//
// The helpers in refs.go ([CanonicalRef], [HubNamespace]) name images the
// way Docker does once they're pulled.
package registry
