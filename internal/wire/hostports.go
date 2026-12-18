package wire

// HostPortsParams asks a node which of a host-networked service's ports
// something on its machine already listens on (MHostPorts), before the
// service moves there. A port the service's own running copy listens on
// there (on the same engine under another node's name) doesn't count: it
// goes before the new one starts.
type HostPortsParams struct {
	Project string `json:"project"`
	Service string `json:"service"`
	Ports   []int  `json:"ports"`
}

// HostPorts is MHostPorts's answer: the ports that are taken, sorted.
type HostPorts struct {
	Taken []int `json:"taken,omitempty"`
}
