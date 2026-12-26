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
	"strconv"
	"strings"

	"cratebug-viva/internal/gamerun"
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
	occupied := map[string]map[string]bool{}
	for _, group := range groups {
		folder, err := destination(w.root, group.Folder)
		if err != nil {
			return err
		}
		folderKey := EntryKey(folder, "")
		names := occupied[folderKey]
		if names == nil {
			existing, err := fs.ReadDir(w.root.FS(), filepath.ToSlash(folder))
			if err != nil {
				return err
			}
			names = map[string]bool{}
			for _, file := range existing {
				if bundleExtension(file.Name()) {
					names[bundleStem(file.Name())] = true
				}
			}
			occupied[folderKey] = names
		}
		for _, bundle := range group.Bundles {
			if bundle.Incomplete || len(bundle.sources) == 0 {
				return fmt.Errorf("%q is missing files", bundle.Name)
			}
			key := strings.ToLower(bundle.Name)
			if names[key] {
				return fmt.Errorf("a mod named %q already exists in this folder", bundle.Name)
			}
			names[key] = true
			for _, source := range bundle.sources {
				files = append(files, installFile{source, filepath.Join(folder, source.name)})
			}
		}
	}
	if len(files) == 0 {
		return nil
	}
	if err := w.rootStorage(); err != nil {
		return err
	}
	stage := filepath.Join(privateDir, "install-"+rand.Text())
	if err := w.root.Mkdir(stage, 0o700); err != nil {
		return err
	}
	defer func() {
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
	return w.applyMoves(ctx, moves, nil)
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
