package pakbridge

import "fmt"

type Format string

const (
	FormatPak     Format = "pak"
	FormatIoStore Format = "iostore"
)

type Status string

const (
	StatusInspected  Status = "inspected"
	StatusIncomplete Status = "incomplete"
	StatusAmbiguous  Status = "ambiguous"
	StatusUnknown    Status = "unknown"
	StatusError      Status = "error"
)

type Report struct {
	Bundles       []Bundle `json:"bundles"`
	RejectedFiles []Issue  `json:"rejected_files"`
}

func (r Report) validate() error {
	if r.Bundles == nil || r.RejectedFiles == nil {
		return fmt.Errorf("pakbridge: incomplete inspection response")
	}
	for _, bundle := range r.Bundles {
		if bundle.Name == "" || bundle.Folder == "" || bundle.FormatEvidence == "" || bundle.Category == "" || bundle.Primary == "" ||
			(bundle.Format != FormatPak && bundle.Format != FormatIoStore) ||
			(bundle.Status != StatusInspected && bundle.Status != StatusIncomplete && bundle.Status != StatusAmbiguous && bundle.Status != StatusUnknown && bundle.Status != StatusError) ||
			bundle.Files.Pak == nil || bundle.Files.Utoc == nil || bundle.Files.Ucas == nil || bundle.Issues == nil {
			return fmt.Errorf("pakbridge: invalid bundle report for %q", bundle.Name)
		}
	}
	return nil
}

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

type BundleFiles struct {
	Pak  []string `json:"pak"`
	Utoc []string `json:"utoc"`
	Ucas []string `json:"ucas"`
}

type Issue struct {
	Code    string  `json:"code"`
	Message string  `json:"message"`
	Path    *string `json:"path"`
}
