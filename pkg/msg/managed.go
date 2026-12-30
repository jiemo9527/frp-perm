package msg

// MetaManaged in a client's metadatas hands its tunnel list over to the server.
const MetaManaged = "managed"

// ManagedConfig is the complete tunnel list of one device and replaces the previous one.
type ManagedConfig struct {
	Publish []ManagedPublish `json:"publish,omitempty"`
	Visit   []ManagedVisit   `json:"visit,omitempty"`
}

type ManagedPublish struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Secret string `json:"secret"`
	Port   int    `json:"port"`
}

type ManagedVisit struct {
	Owner  string `json:"owner"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Secret string `json:"secret"`
	Bind   int    `json:"bind"`
}
