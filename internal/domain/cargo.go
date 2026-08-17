package domain

// CargoType categorizes the type of goods being shipped.
type CargoType string

const (
	CargoEnergyStorage  CargoType = "energy_storage"
	CargoPowerBattery   CargoType = "power_battery"
	CargoLithiumBattery CargoType = "lithium_battery"
	CargoGeneral        CargoType = "general"
)

// ContainerType represents the ISO container size/type.
type ContainerType string

const (
	Container20GP ContainerType = "20GP"
	Container40GP ContainerType = "40GP"
	Container40HQ ContainerType = "40HQ"
)

// LoadType indicates full-container-load or less-than-container-load.
type LoadType string

const (
	LoadFCL LoadType = "FCL"
	LoadLCL LoadType = "LCL"
)

// Cargo describes the physical goods associated with a booking.
type Cargo struct {
	Type                   CargoType     `json:"type"`
	ContainerType          ContainerType `json:"container_type"`
	LoadType               LoadType      `json:"load_type"`
	Value                  float64       `json:"value"`
	WeightKg               float64       `json:"weight_kg"`
	PickupWarehouse        string        `json:"pickup_warehouse"`
	IsTemperatureSensitive bool          `json:"is_temperature_sensitive"`
	IsHazardous            bool          `json:"is_hazardous"`
}

// IsTemperatureSensitiveCargo returns true for energy storage cabinets and
// power batteries that require temperature-controlled full-container transport.
func (c Cargo) IsTemperatureSensitiveCargo() bool {
	return c.Type == CargoEnergyStorage || c.Type == CargoPowerBattery || c.IsTemperatureSensitive
}

// RequiresDGPreDeclaration returns true when the cargo must complete
// destination-port dangerous-goods pre-declaration before loading (Rule 5).
func (c Cargo) RequiresDGPreDeclaration() bool {
	return c.Type == CargoLithiumBattery || c.Type == CargoPowerBattery || c.IsHazardous
}
