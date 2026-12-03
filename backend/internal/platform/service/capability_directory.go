package service

// CapabilityDescriptor is an internal metadata projection, not a runtime
// connection. Keys are used for deduplication and never returned to the model.
type CapabilityDescriptor struct {
	Key, Type, Service, Name, Description, Package, Source string
}

type CapabilityDirectory struct {
	Entries    []CapabilityDescriptor
	Unverified []CapabilityDescriptor
}

const (
	CapabilitySourceEmployeePackage = "employee_package"
	CapabilitySourceAssistantDemo   = "assistant_experience"
	CapabilitySourcePlatform        = "platform_registered"
)
