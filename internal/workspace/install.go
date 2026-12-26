package workspace

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"cratebug-viva/internal/gamerun"
	"cratebug-viva/internal/library"
	"cratebug-viva/internal/modtype"
	"cratebug-viva/internal/pakbridge"

	"github.com/mholt/archives"
)

const maxInstallBytes = 8 << 30

type sourceFile struct {
	path   string
	member string
	name   string
	info   fs.FileInfo
	size   int64
}

type Bundle struct {
	Name       string
	Files      []string
	Incomplete bool
	// Identity from Pakvals inspection (see InspectBundles); empty when
	// inspection was unavailable. Portrait/Hero are portrait asset keys.
	Portrait string
	Hero     string
	HeroName string
	SkinName string
	Category string
	sources  []sourceFile
	replace  *library.Entry
}

// Renamed changes only the destination names, keeping archive members and
// loose source paths intact.
func (b Bundle) Renamed(name string) (Bundle, error) {
	_, priority := NamePriority(b.Name)
	stem, err := newStem(b.Name, strings.TrimSpace(name), priority)
	if err != nil || stem == b.Name {
		return b, err
	}
	b = b.withDestination(stem, "")
	for _, name := range b.Files {
		if err := validateNameLimit(name, 255); err != nil {
			return b, err
		}
	}
	return b, nil
}

func (b Bundle) withDestination(stem, primarySuffix string) Bundle {
	b.Name = stem
	b.Files = slices.Clone(b.Files)
	b.sources = slices.Clone(b.sources)
	rename := func(name string) string {
		if primarySuffix != "" && primaryExtension(name) {
			return stem + primarySuffix
		}
		return stem + filepath.Ext(name)
	}
	for index, name := range b.Files {
		b.Files[index] = rename(name)
	}
	for index, source := range b.sources {
		b.sources[index].name = rename(source.name)
	}
	return b
}

func (b Bundle) Replacing(previous library.Entry) Bundle {
	b = b.withDestination(previous.Name, filepath.Ext(previous.Pak))
	b.replace = &previous
	return b
}

func InstallKey(folder, stem string) string {
	name, _ := NamePriority(stem)
	return EntryKey(folder, strings.ToLower(name))
}

func (w *Workspace) installedBundles(ctx context.Context) (map[string][]library.Entry, error) {
	snapshot, err := library.Discover(ctx, w.root.Name())
	if err != nil {
		return nil, err
	}
	result := map[string][]library.Entry{}
	for _, item := range snapshot.Entries {
		key := InstallKey(item.Folder, item.Name)
		result[key] = append(result[key], item)
	}
	return result, nil
}

func matchingReplacement(entries []library.Entry, old *library.Entry) bool {
	return len(entries) == 1 && old != nil && !entries[0].Ambiguous && !entries[0].Orphaned &&
		EntryKey(entries[0].Folder, entries[0].Name) == EntryKey(old.Folder, old.Name) &&
		entries[0].Revision == old.Revision && slices.Equal(entries[0].Files, old.Files)
}

func PrepareInstall(ctx context.Context, paths []string) ([]Bundle, error) {
	var bundles []Bundle
	groups := map[string]int{}
	seen := map[string]bool{}
	addedPaths := map[string]bool{}
	var total int64
	add := func(file sourceFile, folder string) error {
		name := strings.TrimSuffix(file.name, filepath.Ext(file.name))
		if err := validateName(name); err != nil {
			return err
		}
		if err := validateName(file.name); err != nil {
			return err
		}
		if file.size < 0 || file.size > maxInstallBytes-total {
			return errors.New("the selected mods exceed the 8 GiB install limit")
		}
		key := folder + "\x00" + strings.ToLower(name)
		fileKey := key + "\x00" + strings.ToLower(filepath.Ext(file.name))
		if seen[fileKey] {
			return fmt.Errorf("multiple source files match %q", file.name)
		}
		seen[fileKey] = true
		total += file.size
		index, exists := groups[key]
		if !exists {
			index = len(bundles)
			groups[key] = index
			bundles = append(bundles, Bundle{Name: name})
		}
		bundles[index].Files = append(bundles[index].Files, file.name)
		bundles[index].sources = append(bundles[index].sources, file)
		return nil
	}
	for _, filename := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !filepath.IsAbs(filename) {
			return nil, fmt.Errorf("source path must be absolute: %q", filename)
		}
		info, err := os.Lstat(filename)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%q is not a regular file", filename)
		}
		if bundleExtension(filename) {
			if addedPaths[filename] {
				continue // already gathered as a sibling of an earlier selection
			}
			if err := add(sourceFile{path: filename, name: filepath.Base(filename), info: info, size: info.Size()}, filepath.Dir(filename)); err != nil {
				return nil, err
			}
			addedPaths[filename] = true
			// Selecting one loose member installs the whole bundle: gather
			// same-stem companions from the source folder.
			dir := filepath.Dir(filename)
			stem := bundleStem(filepath.Base(filename))
			siblings, err := os.ReadDir(dir)
			if err != nil {
				return nil, err
			}
			for _, sibling := range siblings {
				if sibling.IsDir() || !bundleExtension(sibling.Name()) || bundleStem(sibling.Name()) != stem {
					continue
				}
				siblingPath := filepath.Join(dir, sibling.Name())
				if addedPaths[siblingPath] {
					continue
				}
				siblingInfo, err := os.Lstat(siblingPath)
				if err != nil {
					return nil, err
				}
				if !siblingInfo.Mode().IsRegular() {
					continue
				}
				addedPaths[siblingPath] = true
				if err := add(sourceFile{path: siblingPath, name: sibling.Name(), info: siblingInfo, size: siblingInfo.Size()}, dir); err != nil {
					return nil, err
				}
			}
			continue
		}
		if !isArchiveFile(filename) {
			return nil, fmt.Errorf("unsupported file %q. Choose a ZIP, RAR, 7Z, TAR, PAK, UTOC or UCAS file", filepath.Base(filename))
		}
		var handlerErr error
		collectErr := eachArchiveFile(ctx, filename, func(cleaned string, entry archives.FileInfo) error {
			if !bundleExtension(cleaned) {
				return nil
			}
			if entry.Size() > maxInstallBytes {
				handlerErr = errors.New("an archive entry exceeds the 8 GiB install limit")
				return handlerErr
			}
			if err := add(sourceFile{path: filename, member: cleaned, name: path.Base(cleaned), info: info, size: entry.Size()}, filename+"\x00"+path.Dir(cleaned)); err != nil {
				handlerErr = err
				return err
			}
			return nil
		})
		if handlerErr != nil {
			return nil, handlerErr
		}
		if collectErr != nil {
			if strings.EqualFold(filepath.Ext(filename), ".zip") {
				return nil, fmt.Errorf("%q is not a valid ZIP file", filepath.Base(filename))
			}
			return nil, fmt.Errorf("read archive %q: %w", filepath.Base(filename), collectErr)
		}
	}
	for index := range bundles {
		bundle := &bundles[index]
		pak := false
		for _, file := range bundle.Files {
			if primaryExtension(file) {
				pak = true
			}
		}
		bundle.Incomplete = !pak || seenExtension(bundle.Files, ".utoc") != seenExtension(bundle.Files, ".ucas")
	}
	if len(bundles) == 0 {
		return nil, errors.New("no supported mod files found")
	}
	return bundles, nil
}

func seenExtension(names []string, extension string) bool {
	for _, name := range names {
		if strings.EqualFold(filepath.Ext(name), extension) {
			return true
		}
	}
	return false
}

func bundleExtension(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pak", ".pak_crateoff", ".pak_disabled", ".bak_bento", ".utoc", ".ucas":
		return true
	}
	return false
}

func primaryExtension(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pak", ".pak_crateoff", ".pak_disabled", ".bak_bento":
		return true
	}
	return false
}

func bundleStem(name string) string {
	return strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
}

type InstallGroup struct {
	Folder  string
	Bundles []Bundle
}

func (w *Workspace) Install(ctx context.Context, folder string, bundles []Bundle) error {
	return w.InstallBatch(ctx, []InstallGroup{{Folder: folder, Bundles: bundles}})
}

// InstallBatch stages every file before publishing any destination. One move
// transaction rolls back files in all folders if publishing fails.
func (w *Workspace) InstallBatch(ctx context.Context, groups []InstallGroup) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := gamerun.Check(); err != nil {
		return err
	}
	type installFile struct {
		source sourceFile
		target string
	}
	var files []installFile
	existing, err := w.installedBundles(ctx)
	if err != nil {
		return err
	}
	planned := map[string]bool{}
	replaced := map[string]*library.Entry{}
	var previousFiles []string
	for _, group := range groups {
		folder, err := destination(w.root, group.Folder)
		if err != nil {
			return err
		}
		for _, bundle := range group.Bundles {
			if bundle.Incomplete || len(bundle.sources) == 0 {
				return fmt.Errorf("%q is missing files", bundle.Name)
			}
			key := InstallKey(folder, bundle.Name)
			switch {
			case planned[key]:
				return fmt.Errorf("multiple selected mods target %q", bundle.Name)
			case bundle.replace != nil:
				if !matchingReplacement(existing[key], bundle.replace) {
					return fmt.Errorf("the mod to replace changed: %q. Review the install again", bundle.Name)
				}
				replaced[key] = bundle.replace
				for _, path := range existing[key][0].Files {
					relative, err := filepath.Rel(w.root.Name(), path)
					if err != nil {
						return err
					}
					previousFiles = append(previousFiles, relative)
				}
			case len(existing[key]) != 0:
				return fmt.Errorf("a mod named %q already exists in this folder", bundle.Name)
			}
			planned[key] = true
			for _, source := range bundle.sources {
				if err := validateNameLimit(source.name, 255); err != nil {
					return err
				}
				files = append(files, installFile{source, filepath.Join(folder, source.name)})
			}
		}
	}
	if len(files) == 0 {
		return nil
	}
	for _, previous := range previousFiles {
		info, err := w.root.Lstat(previous)
		if err != nil {
			return err
		}
		for _, file := range files {
			if os.SameFile(info, file.source.info) {
				return fmt.Errorf("cannot replace %q because it is also an install source", previous)
			}
		}
	}
	if err := w.rootStorage(); err != nil {
		return err
	}
	stage := filepath.Join(privateDir, "install-"+rand.Text())
	if err := w.root.Mkdir(stage, 0o700); err != nil {
		return err
	}
	var parked []move
	defer func() {
		if err != nil {
			for _, file := range parked {
				if _, statErr := w.root.Lstat(file.to); !errors.Is(statErr, fs.ErrNotExist) {
					err = errors.Join(err, fmt.Errorf("original files may still be in %q", filepath.Join(w.root.Name(), stage)))
					return
				}
			}
		}
		err = errors.Join(err, w.root.RemoveAll(stage))
		_ = w.root.Remove(privateDir) // succeeds only when tags and recovery are elsewhere
	}()
	var moves []move
	for index, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		staged := filepath.Join(stage, strconv.Itoa(index))
		if err := w.stageFile(ctx, file.source, staged); err != nil {
			return fmt.Errorf("could not copy %s: %w", file.source.name, err)
		}
		moves = append(moves, move{staged, file.target})
	}
	if err := gamerun.Check(); err != nil {
		return err
	}
	if len(replaced) == 0 {
		return w.applyMoves(ctx, moves, nil)
	}
	existing, err = w.installedBundles(ctx)
	if err != nil {
		return err
	}
	for key, old := range replaced {
		if !matchingReplacement(existing[key], old) {
			return fmt.Errorf("the mod to replace changed: %q. Review the install again", old.Name)
		}
	}
	for index, file := range previousFiles {
		parked = append(parked, move{file, filepath.Join(stage, "previous-"+strconv.Itoa(index))})
	}
	return w.applyMoves(ctx, parked, func() error { return w.applyMoves(ctx, moves, nil) })
}

func (w *Workspace) stageFile(ctx context.Context, source sourceFile, staged string) (err error) {
	info, err := os.Lstat(source.path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !os.SameFile(info, source.info) || info.Size() != source.info.Size() || !info.ModTime().Equal(source.info.ModTime()) {
		return errors.New("source changed since review")
	}
	output, err := w.root.OpenFile(staged, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if source.member != "" {
		written, readErr := readArchiveMember(ctx, source.path, source.member, output)
		if err := errors.Join(readErr, output.Close()); err != nil {
			return err
		}
		if written != source.size {
			return errors.New("source size changed since review")
		}
		return nil
	}
	var input io.ReadCloser
	input, err = os.Open(source.path)
	if err != nil {
		_ = output.Close()
		return err
	}
	defer func() { err = errors.Join(err, input.Close()) }()
	written, copyErr := io.Copy(output, io.LimitReader(installReader{ctx, input}, source.size+1))
	if err := errors.Join(copyErr, output.Close()); err != nil {
		return err
	}
	if written != source.size {
		return errors.New("source size changed since review")
	}
	return nil
}

type installReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r installReader) Read(data []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(data)
}

// InspectBundles fills in preview details when Pakvals can read the files.
func InspectBundles(ctx context.Context, bundles []Bundle, characterCache string) error {
	owner := map[string]int{}
	var files []string
	var tempDirs []string
	defer func() {
		for _, dir := range tempDirs {
			os.RemoveAll(dir)
		}
	}()
	own := func(path string, index int) {
		key := strings.ToLower(filepath.Clean(path))
		if _, exists := owner[key]; !exists {
			owner[key] = index
			files = append(files, path)
		}
	}
	type archiveMember struct {
		bundle int
		source sourceFile
	}
	var members []archiveMember
	for index := range bundles {
		for _, source := range bundles[index].sources {
			if source.member == "" {
				own(source.path, index)
			} else {
				members = append(members, archiveMember{index, source})
			}
		}
	}
	if len(members) > 0 {
		tempRoot, err := os.MkdirTemp("", "cratebug-inspect-*")
		if err != nil {
			return err
		}
		tempDirs = append(tempDirs, tempRoot)
		byArchive := map[string][]archiveMember{}
		for _, member := range members {
			byArchive[member.source.path] = append(byArchive[member.source.path], member)
		}
		for archivePath, group := range byArchive {
			for _, member := range group {
				dir := filepath.Join(tempRoot, fmt.Sprintf("bundle-%d", member.bundle))
				if err := os.MkdirAll(dir, 0o700); err != nil {
					continue
				}
				dest := filepath.Join(dir, member.source.name)
				out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
				if err != nil {
					continue
				}
				written, readErr := readArchiveMember(ctx, archivePath, member.source.member, out)
				closeErr := out.Close()
				if readErr == nil && closeErr == nil && written == member.source.size {
					own(dest, member.bundle)
				}
			}
		}
	}
	if len(files) == 0 {
		return nil
	}
	executable, err := pakbridge.LocateWorker()
	if err != nil {
		return err
	}
	worker, err := pakbridge.Start(ctx, executable)
	if err != nil {
		return err
	}
	report, inspectErr := worker.Inspect(ctx, files)
	closeErr := worker.Close()
	if inspectErr != nil {
		return inspectErr
	}
	if closeErr != nil {
		return closeErr
	}
	table, _ := modtype.CachedCharacterTable(characterCache)
	for _, bundle := range report.Bundles {
		index, owners := -1, 0
		all := append(append(append([]string{}, bundle.Files.Pak...), bundle.Files.Utoc...), bundle.Files.Ucas...)
		for _, file := range all {
			if ownerIndex, ok := owner[strings.ToLower(filepath.Clean(file))]; ok {
				index, owners = ownerIndex, owners+1
			}
		}
		if owners == 0 {
			continue
		}
		// Confirm every file belongs to the same prepared bundle.
		belongs := true
		for _, file := range all {
			if ownerIndex, ok := owner[strings.ToLower(filepath.Clean(file))]; !ok || ownerIndex != index {
				belongs = false
			}
		}
		if !belongs {
			continue
		}
		var paths []string
		for _, listing := range [][]string{bundle.PakPaths, bundle.IoStorePaths} {
			for _, path := range listing {
				paths = append(paths, strings.ReplaceAll(path, `\`, "/"))
			}
		}
		heroID, heroName, skinID, skinName := modtype.ResolveCharacter(table, paths)
		bundles[index].Hero = heroID
		bundles[index].Portrait = skinID
		bundles[index].HeroName = heroName
		bundles[index].SkinName = skinName
		bundles[index].Category = bundle.Category
	}
	return nil
}
