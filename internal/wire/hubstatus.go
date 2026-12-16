package wire

import "time"

// A hub's status, for the control plane that shows it to a team
// (FeatHubStatus). A hub answers these only to the control planes its
// operator named; an older hub answers "unknown method", and the caller
// shows the hub as not answering.
const (
	// MHubStatus: control plane -> hub, no params -> HubStatus. The nodes
	// connected to the hub now and the streams it relays.
	MHubStatus = "hubStatus"
	// MGitHubStatus: control plane -> hub, no params -> GitHubStatus. The
	// hub's GitHub App, its grants and its recent webhook deliveries.
	MGitHubStatus = "githubStatus"
)

// HubStatus is what a hub sees now. It knows nodes by name and
// certificate only: which team each belongs to is the caller's to say.
type HubStatus struct {
	Name    string     `json:"name"`
	Build   string     `json:"build,omitempty"`
	Started time.Time  `json:"started,omitzero"`
	Time    time.Time  `json:"time"`
	Nodes   []HubNode  `json:"nodes"`
	Relays  []HubRelay `json:"relays"`
}

// HubNode is a node connected to the hub.
type HubNode struct {
	Name        string    `json:"name"`
	Fingerprint string    `json:"fingerprint"`
	Kind        string    `json:"kind"` // the hub's link kind: member, mostly
	Since       time.Time `json:"since"`
	Build       string    `json:"build,omitempty"`
}

// HubRelay is a stream the hub relays between two nodes. BytesOut went
// From to To. RateBps is both ways together, over the time since the hub
// last sampled it (since it began, on the first sample). Quiet says
// nothing but keepalives crossed it lately, as for the relayed standby a
// hole-punched link keeps.
type HubRelay struct {
	From     string    `json:"from"`
	To       string    `json:"to"`
	Since    time.Time `json:"since"`
	BytesOut uint64    `json:"bytesOut"`
	BytesIn  uint64    `json:"bytesIn"`
	RateBps  float64   `json:"rateBps"`
	Quiet    bool      `json:"quiet,omitempty"`
}

// GitHubStatus is a hub's GitHub App, as the control plane shows it. App
// is "" when the hub has none.
type GitHubStatus struct {
	App        string           `json:"app"` // slug
	Name       string           `json:"name,omitempty"`
	Owner      string           `json:"owner,omitempty"`
	URL        string           `json:"url,omitempty"`
	Webhooks   bool             `json:"webhooks"` // the hub takes webhooks
	WebhookURL string           `json:"webhookURL,omitempty"`
	Grants     []GitHubGrant    `json:"grants"`
	Deliveries []GitHubDelivery `json:"deliveries"` // newest first
}

// GitHubGrant lets the node with this name and certificate fetch Repo.
type GitHubGrant struct {
	Repo        string `json:"repo"`
	Node        string `json:"node"`
	Fingerprint string `json:"fingerprint"`
}

// GitHubDelivery is one webhook delivery the hub took, and what came of
// it. Result is taken (a push to the default branch, its agents told),
// skipped (another branch, a tag, an event the App doesn't act on) or
// refused (a bad signature or a replay). Told and Missed are the agents
// told of a taken push, and those that couldn't be.
type GitHubDelivery struct {
	ID      string    `json:"id,omitempty"`
	At      time.Time `json:"at"`
	Event   string    `json:"event"`
	Repo    string    `json:"repo,omitempty"`
	Branch  string    `json:"branch,omitempty"`
	SHA     string    `json:"sha,omitempty"`
	By      string    `json:"by,omitempty"`
	Message string    `json:"message,omitempty"`
	Result  string    `json:"result"`
	Detail  string    `json:"detail,omitempty"`
	Told    []string  `json:"told,omitempty"`
	Missed  []string  `json:"missed,omitempty"`
}
