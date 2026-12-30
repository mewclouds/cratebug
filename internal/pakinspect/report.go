// Package pakinspect inspects Marvel Rivals PAK and IoStore bundles without modifying them.
package pakinspect

// Format identifies a bundle's container format.
type Format string

const (
	FormatPak     Format = "pak"
	FormatIoStore Format = "iostore"
)

// Status summarizes the result of inspecting a bundle.
type Status string

const (
	StatusInspected  Status = "inspected"
	StatusIncomplete Status = "incomplete"
	StatusAmbiguous  Status = "ambiguous"
	StatusUnknown    Status = "unknown"
	StatusError      Status = "error"
)

// Report holds all inspected bundles and any unsupported input files.
type Report struct {
	Bundles       []Bundle `json:"bundles"`
	RejectedFiles []Issue  `json:"rejected_files"`
}

// Bundle describes one grouped mod bundle and its read-only inspection output.
type Bundle struct {
	Name              string      `json:"name"`
	Folder            string      `json:"folder"`
	Format            Format      `json:"format"`
	FormatEvidence    string      `json:"format_evidence"`
	Status            Status      `json:"status"`
	Files             BundleFiles `json:"files"`
	PakPaths          []string    `json:"pak_paths"`
	IoStorePaths      []string    `json:"io_store_paths"`
	IoStoreEncrypted  *bool       `json:"io_store_encrypted"`
	PakIndexEncrypted *bool       `json:"pak_index_encrypted"`
	Issues            []Issue     `json:"issues"`
	Category          string      `json:"category"`
	Primary           string      `json:"primary"`
	Enabled           bool        `json:"enabled"`
}

// BundleFiles groups the supplied disk paths for a bundle by role.
type BundleFiles struct {
	Pak  []string `json:"pak"`
	Utoc []string `json:"utoc"`
	Ucas []string `json:"ucas"`
}

// Issue describes a bundle or input-file problem encountered during inspection.
type Issue struct {
	Code    string  `json:"code"`
	Message string  `json:"message"`
	Path    *string `json:"path"`
}
