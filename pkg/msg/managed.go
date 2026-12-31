package msg

import "net/netip"

// Additional listeners must never accept wildcard, LAN or remote addresses.
func ValidLoopback(addr string) bool {
	ip, err := netip.ParseAddr(addr)
	if err != nil || !ip.Is4() {
		return false
	}
	a := ip.As4()
	return a[0] == 127 && a[1] == 20 && a[3] != 0 && a[3] != 255
}

// MetaManaged in a client's metadatas hands its tunnel list over to the server.
const MetaManaged = "managed"

// Reports are bound to the current control connection, never a client-supplied device id.
type ManagedReport struct {
	// Probe replies are not configuration acknowledgements.
	ProbeID    string            `json:"probeID,omitempty"`
	ProbeState string            `json:"probeState,omitempty"`
	Revision   string            `json:"revision"`
	Error      string            `json:"error,omitempty"`
	Renewed    string            `json:"renewed,omitempty"`
	RenewError bool              `json:"renewError,omitempty"`
	Services   map[string]string `json:"services,omitempty"`
	Visits     map[string]string `json:"visits,omitempty"`
}

// ManagedProbe names an existing visitor, never an arbitrary address.
type ManagedProbe struct {
	ID     string `json:"id"`
	Target string `json:"target"`
}

// Unless Probe is set, ManagedConfig replaces the entire tunnel list.
type ManagedConfig struct {
	Probe     *ManagedProbe    `json:"probe,omitempty"`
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
	RDP       bool   `json:"rdp,omitempty"`
	Label     string `json:"label,omitempty"`
	Loopback  string `json:"loopback,omitempty"`
	LocalPort int    `json:"localPort,omitempty"`
	Owner     string `json:"owner"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Secret    string `json:"secret"`
	Bind      int    `json:"bind"`
}
