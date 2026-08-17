package domain

// Port represents a shipping port.
type Port struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Region string `json:"region"`
}

// Predefined origin and destination ports.
var (
	PortNingboZhoushan = Port{Code: "CNNBO", Name: "Ningbo-Zhoushan Chuanshan", Region: "CN"}
	PortRotterdam      = Port{Code: "NLRTM", Name: "Rotterdam", Region: "EU"}
	PortHamburg        = Port{Code: "DEHAM", Name: "Hamburg", Region: "EU"}
)

// KnownPorts maps port codes to Port values.
var KnownPorts = map[string]Port{
	PortNingboZhoushan.Code: PortNingboZhoushan,
	PortRotterdam.Code:      PortRotterdam,
	PortHamburg.Code:        PortHamburg,
}

// IsValidPort returns true if the port code is recognized.
func IsValidPort(code string) bool {
	_, ok := KnownPorts[code]
	return ok
}

// GetPort returns the Port for a code, or false if unknown.
func GetPort(code string) (Port, bool) {
	p, ok := KnownPorts[code]
	return p, ok
}
