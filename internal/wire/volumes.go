package wire

// VolumesParams asks about a project's named volumes on a node (MVolumes).
type VolumesParams struct {
	Project string   `json:"project"`
	Volumes []string `json:"volumes"`
}

// VolumesInfo is MVolumes' result.
type VolumesInfo struct {
	Engine  string        `json:"engine"` // the Docker engine's ID
	Volumes []VolumeState `json:"volumes"`
	// Arch is the CPU architecture the node's services run on, as Go
	// names it (amd64, arm64); "" from an older node, or one that can't
	// tell.
	Arch string `json:"arch,omitempty"`
}

// VolumeState is one volume on a node.
type VolumeState struct {
	Name   string `json:"name"`
	Exists bool   `json:"exists"`
	Empty  bool   `json:"empty"`
	Size   int64  `json:"size"` // bytes; -1 if unknown
}

// VolumeParams names a volume: volumeIn's header params, and
// MRemoveVolume's.
type VolumeParams struct {
	Project string `json:"project"`
	Volume  string `json:"volume"`
	Ticket  string `json:"ticket,omitempty"` // volumeIn from a peer
	Owner   string `json:"owner,omitempty"`  // volumeIn from a peer: whose volume
	// Encoding is how a volumeIn archive is compressed: "" for not at all,
	// or EncodingZstd. A sender compresses only for a receiver with the
	// volumeZstd feature.
	Encoding string `json:"encoding,omitempty"`
}

// EncodingZstd is an archive compressed with Zstandard.
const EncodingZstd = "zstd"

// VolumeTransfer is one volume going from one node to another, by ticket:
// MVolumeExpect on the receiver (Peer: the sender), then MVolumeSend on the
// sender (Peer: the receiver), which opens volumeIn to the receiver.
type VolumeTransfer struct {
	Project string `json:"project"`
	Volume  string `json:"volume"`
	Peer    string `json:"peer"`
	Ticket  string `json:"ticket"`
	// Size is the volume's x-displacer.size and Data the source's
	// measure of it, both in bytes and 0 if unknown: the receiver sizes
	// a new volume by them (engine.NewVolume). Only MVolumeExpect
	// carries them, and an older agent ignores them.
	Size int64 `json:"size,omitempty"`
	Data int64 `json:"data,omitempty"`
}

// VolumeCopied is how much a volume transfer carried.
type VolumeCopied struct {
	Bytes int64 `json:"bytes"`
	// Wire is what crossed the link for a compressed archive; 0 when it
	// wasn't compressed.
	Wire int64 `json:"wire,omitempty"`
}

// VolumeRename moves a project's volume to another of its names
// (MRenameVolume): a server keeps its older copy aside before newer data
// comes back to it.
type VolumeRename struct {
	Project string `json:"project"`
	Volume  string `json:"volume"`
	To      string `json:"to"`
}
