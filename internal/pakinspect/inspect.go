package pakinspect

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

const inspectParallelism = 4

// Inspect groups absolute bundle file paths by folder and base name and
// inspects each bundle read-only. Nil path slices mean inspection could not
// read the listing; non-nil empty slices mean the container holds no entries.
func Inspect(ctx context.Context, paths []string) (Report, error) {
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			return Report{}, errors.New("pakinspect: every file path must be absolute")
		}
	}

	ignoreCase := runtime.GOOS == "windows"
	seen := make(map[string]bool, len(paths))
	groups := map[string][]string{}
	var order []string
	rejected := []Issue{}

	for _, raw := range paths {
		dedupKey := raw
		if ignoreCase {
			dedupKey = strings.ToLower(raw)
		}
		if seen[dedupKey] {
			continue
		}
		seen[dedupKey] = true

		ext := strings.ToLower(filepath.Ext(raw))
		if !isSupportedExtension(ext) {
			pathCopy := raw
			rejected = append(rejected, Issue{Code: "unsupported_file", Message: "Unsupported file.", Path: &pathCopy})
			continue
		}
		dir := filepath.Dir(raw)
		folderKey := dir
		if ignoreCase {
			folderKey = strings.ToLower(dir)
		}
		base := filepath.Base(raw)
		stem := strings.TrimSuffix(base, filepath.Ext(base))
		groupKey := folderKey + "\x00" + strings.ToLower(stem)
		if _, exists := groups[groupKey]; !exists {
			order = append(order, groupKey)
		}
		groups[groupKey] = append(groups[groupKey], raw)
	}

	bundles := make([]Bundle, len(order))
	if len(order) == 0 {
		return Report{Bundles: bundles, RejectedFiles: rejected}, nil
	}

	workers := min(inspectParallelism, len(order))
	jobs := make(chan int, len(order))
	for i := range order {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				bundles[idx] = inspectGroup(groups[order[idx]])
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	return Report{Bundles: bundles, RejectedFiles: rejected}, nil
}

func isSupportedExtension(ext string) bool {
	switch ext {
	case ".pak", ".pak_crateoff", ".pak_disabled", ".bak_bento", ".utoc", ".ucas":
		return true
	}
	return false
}

func isPrimaryExtension(ext string) bool {
	switch ext {
	case ".pak", ".pak_crateoff", ".pak_disabled", ".bak_bento":
		return true
	}
	return false
}

func inspectGroup(groupPaths []string) Bundle {
	pak := []string{}
	utoc := []string{}
	ucas := []string{}
	for _, p := range groupPaths {
		ext := strings.ToLower(filepath.Ext(p))
		switch {
		case isPrimaryExtension(ext):
			pak = append(pak, p)
		case ext == ".utoc":
			utoc = append(utoc, p)
		case ext == ".ucas":
			ucas = append(ucas, p)
		}
	}

	issues := []Issue{}
	addIssue := func(code, message string, path *string) {
		issues = append(issues, Issue{Code: code, Message: message, Path: path})
	}

	var pakPaths, ioPaths []string
	var pakEncrypted, ioEncrypted *bool

	ambiguous := len(pak) > 1 || len(utoc) > 1 || len(ucas) > 1
	if ambiguous {
		addIssue("ambiguous_files", "Multiple files match this bundle.", nil)
	}
	if len(pak) == 1 {
		p := pak[0]
		listed, enc, err := readPak(p)
		if err != nil {
			pathCopy := p
			addIssue("pak_read_failed", err.Error(), &pathCopy)
		} else {
			pakPaths = listed
			encCopy := enc
			pakEncrypted = &encCopy
		}
	}

	ioStore := len(utoc) > 0 || len(ucas) > 0 || containsChunknames(pakPaths)
	if ioStore {
		if len(pak) == 0 {
			addIssue("pak_not_supplied", "PAK was not supplied.", nil)
		}
		if len(utoc) == 0 {
			addIssue("utoc_not_supplied", "UTOC was not supplied.", nil)
		}
		if len(ucas) == 0 {
			addIssue("ucas_not_supplied", "UCAS was not supplied.", nil)
		}
		if len(utoc) == 1 {
			var ioErr error
			if len(ucas) == 1 {
				if _, statErr := os.Stat(ucas[0]); statErr != nil {
					ioErr = statErr
				} else {
					listed, enc, err := readUtoc(utoc[0])
					if err != nil {
						ioErr = err
					} else {
						ioPaths = listed
						encCopy := enc
						ioEncrypted = &encCopy
					}
				}
			}
			if ioEncrypted == nil {
				enc, err := readUtocEncrypted(utoc[0])
				if err != nil {
					pathCopy := utoc[0]
					addIssue("utoc_read_failed", err.Error(), &pathCopy)
				} else {
					encCopy := enc
					ioEncrypted = &encCopy
				}
			}
			if ioErr != nil {
				pathCopy := utoc[0]
				addIssue("iostore_read_failed", ioErr.Error(), &pathCopy)
			}
		}
	}

	missing := len(pak) == 0 || (ioStore && (len(utoc) == 0 || len(ucas) == 0))
	failed := (len(pak) == 1 && pakPaths == nil) || (ioStore && len(utoc) == 1 && len(ucas) == 1 && ioPaths == nil)
	uncertain := !ioStore && pakPaths != nil && len(pakPaths) == 0
	if uncertain {
		addIssue("format_unknown", "An empty PAK may be a standalone archive or an IoStore companion.", nil)
	}

	status := StatusInspected
	switch {
	case ambiguous:
		status = StatusAmbiguous
	case missing:
		status = StatusIncomplete
	case failed:
		status = StatusError
	case uncertain:
		status = StatusUnknown
	}

	firstBase := filepath.Base(groupPaths[0])
	bundleName := strings.TrimSuffix(firstBase, filepath.Ext(firstBase))
	bundleFolder := filepath.Dir(groupPaths[0])

	sortedPak := append([]string(nil), pak...)
	sort.Slice(sortedPak, func(i, j int) bool {
		return strings.ToLower(sortedPak[i]) < strings.ToLower(sortedPak[j])
	})
	primaryFile := ""
	if len(sortedPak) > 0 {
		primaryFile = sortedPak[0]
	}
	primary := bundleName + ".pak"
	enabled := false
	if primaryFile != "" {
		primary = filepath.Base(primaryFile)
		enabled = strings.EqualFold(filepath.Ext(primaryFile), ".pak")
	}

	format := FormatPak
	if ioStore {
		format = FormatIoStore
	}
	formatEvidence := "supplied_file_names"
	if uncertain {
		formatEvidence = "unknown"
	}

	allPaths := make([]string, 0, len(pakPaths)+len(ioPaths))
	for _, p := range pakPaths {
		allPaths = append(allPaths, strings.ReplaceAll(p, `\`, "/"))
	}
	for _, p := range ioPaths {
		allPaths = append(allPaths, strings.ReplaceAll(p, `\`, "/"))
	}

	return Bundle{
		Name:              bundleName,
		Folder:            bundleFolder,
		Format:            format,
		FormatEvidence:    formatEvidence,
		Status:            status,
		Files:             BundleFiles{Pak: pak, Utoc: utoc, Ucas: ucas},
		PakPaths:          pakPaths,
		IoStorePaths:      ioPaths,
		IoStoreEncrypted:  ioEncrypted,
		PakIndexEncrypted: pakEncrypted,
		Issues:            issues,
		Category:          ClassifyCategory(allPaths),
		Primary:           primary,
		Enabled:           enabled,
	}
}

func containsChunknames(paths []string) bool {
	for _, p := range paths {
		if strings.EqualFold(filepath.Base(strings.ReplaceAll(p, `\`, "/")), "chunknames") {
			return true
		}
	}
	return false
}
