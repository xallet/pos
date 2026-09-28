package runtime

// driveCreateRequest is decoded by the storage interface Package and passed
// to the kernel-owned drive source.
type driveCreateRequest struct {
	Provider          string   `json:"provider"`
	ProviderAccountID string   `json:"providerAccountId"`
	Name              string   `json:"name"`
	RootFolder        string   `json:"rootFolder"`
	SecretRef         string   `json:"secretRef"`
	Capabilities      []string `json:"capabilities"`
}
