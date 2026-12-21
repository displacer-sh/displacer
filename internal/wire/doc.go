// Package wire defines the messages displacer nodes send each other over a
// tunnel: laptops, agents on servers, hubs and control planes.
//
// A link between two nodes starts with a handshake. The connecting node
// sends a Hello and the other answers with a HelloReply. Both carry the
// sender's Version, which says what build it runs, which protocol levels it
// speaks and which features it has.
//
// After the handshake, every stream on the link begins with one JSON line,
// a Header. What follows depends on its Op:
//
//   - OpDial carries raw TCP bytes to a service's port.
//   - OpRPC calls Header.Method with Header.Params and gets one Response
//     line back.
//   - OpBuild and OpVolumeIn carry a tar archive (a build context or a
//     volume's contents), then a Response line.
//   - OpRelay asks the receiving node to join the stream to one it opens to
//     Header.Node, where it arrives as OpRelayed. The two ends then run their
//     own handshake through it.
//   - OpDBOut, OpDBIn and OpAgentLogs stream a database dump or an agent's
//     log records.
//   - OpBench carries throwaway data one way, to measure the link.
//   - OpRun runs a command in a service and streams what it prints.
//
// Nodes of different releases talk to each other, so the wire only grows.
// Fields are added, optional and with omitempty, and never renamed,
// removed or given a new type or meaning. A method, op or field whose
// absence changes what happens comes with a Feature, and a caller checks
// the other node has it (Need, GateSpec) before relying on it. Proto goes
// up only for a break that can't be handled that way. The tests keep
// samples of every message from each release in testdata and fail when the
// current code can't read one.
package wire
