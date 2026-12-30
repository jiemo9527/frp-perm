package msg

// MetaManaged in a client's metadatas hands its tunnel list over to the server.
const MetaManaged = "managed"

// Reports are bound to the current control connection, never a client-supplied device id.
type ManagedReport struct {
	Revision   string            `json:"revision"`
	Error      string            `json:"error,omitempty"`
	Renewed    string            `json:"renewed,omitempty"`
	RenewError bool              `json:"renewError,omitempty"`
	Services   map[string]string `json:"services,omitempty"`
	Visits     map[string]string `json:"visits,omitempty"`
}

// ManagedConfig is the complete tunnel list of one device and replaces the previous one.
type ManagedConfig struct {
	Revision  string           `json:"revision,omitempty"`
	RenewCert string           `json:"renewCert,omitempty"`
	Publish   []ManagedPublish `json:"publish,omitempty"`
	Visit     []ManagedVisit   `json:"visit,omitempty"`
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
