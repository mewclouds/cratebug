package workspace

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"cratebug-viva/internal/modtype"
	"cratebug-viva/internal/pakbridge"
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
		if !strings.EqualFold(filepath.Ext(filename), ".zip") {
			return nil, fmt.Errorf("unsupported file %q. Choose a ZIP, PAK, UTOC or UCAS file", filepath.Base(filename))
		}
		archive, err := zip.OpenReader(filename)
		if errors.Is(err, zip.ErrFormat) {
			return nil, fmt.Errorf("%q is not a valid ZIP file", filepath.Base(filename))
		}
		if err != nil {
			return nil, err
		}
		for _, member := range archive.File {
			if err = ctx.Err(); err != nil {
				break
			}
			if !bundleExtension(member.Name) {
				continue
			}
			if !fs.ValidPath(member.Name) || strings.ContainsAny(member.Name, `\:`) || !member.Mode().IsRegular() {
				err = fmt.Errorf("unsafe path in ZIP: %q", member.Name)
				break
			}
			if member.UncompressedSize64 > maxInstallBytes {
				err = errors.New("the ZIP exceeds the 8 GiB install limit")
				break
			}
			err = add(sourceFile{path: filename, member: member.Name, name: path.Base(member.Name), info: info, size: int64(member.UncompressedSize64)}, filename+"\x00"+path.Dir(member.Name))
			if err != nil {
				break
			}
		}
		if err := errors.Join(err, archive.Close()); err != nil {
			return nil, err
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

func (w *Workspace) Install(ctx context.Context, folder string, bundles []Bundle) (err error) {
	folder, err = destination(w.root, folder)
	if err != nil {
		return err
	}
	existing, err := fs.ReadDir(w.root.FS(), filepath.ToSlash(folder))
	if err != nil {
		return err
	}
	occupied := map[string]bool{}
	for _, file := range existing {
		name := file.Name()
		switch strings.ToLower(filepath.Ext(name)) {
		case ".pak", ".utoc", ".ucas", ".pak_crateoff", ".pak_disabled", ".bak_bento":
			occupied[strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))] = true
		}
	}
	for _, bundle := range bundles {
		if bundle.Incomplete || len(bundle.sources) == 0 {
			return fmt.Errorf("%q is missing files", bundle.Name)
		}
		key := strings.ToLower(bundle.Name)
		if occupied[key] {
			return fmt.Errorf("a mod named %q already exists in this folder", bundle.Name)
		}
		occupied[key] = true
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
	archives := map[string]*zip.ReadCloser{}
	defer func() {
		for _, archive := range archives {
			err = errors.Join(err, archive.Close())
		}
	}()
	var moves []move
	for _, bundle := range bundles {
		for _, file := range bundle.sources {
			if err := ctx.Err(); err != nil {
				return err
			}
			staged := filepath.Join(stage, file.name)
			if err := w.stageFile(ctx, file, staged, archives); err != nil {
				return fmt.Errorf("could not copy %s: %w", file.name, err)
			}
			moves = append(moves, move{staged, filepath.Join(folder, file.name)})
		}
	}
	return w.applyMoves(ctx, moves, nil)
}

func (w *Workspace) stageFile(ctx context.Context, source sourceFile, staged string, archives map[string]*zip.ReadCloser) (err error) {
	info, err := os.Lstat(source.path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !os.SameFile(info, source.info) || info.Size() != source.info.Size() || !info.ModTime().Equal(source.info.ModTime()) {
		return errors.New("source changed since review")
	}
	var input io.ReadCloser
	if source.member == "" {
		input, err = os.Open(source.path)
	} else {
		archive := archives[source.path]
		if archive == nil {
			archive, err = zip.OpenReader(source.path)
			if err != nil {
				return err
			}
			archives[source.path] = archive
		}
		input, err = archive.Open(source.member)
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, input.Close()) }()
	output, err := w.root.OpenFile(staged, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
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
	type zipMember struct {
		bundle int
		source sourceFile
	}
	var members []zipMember
	for index := range bundles {
		for _, source := range bundles[index].sources {
			if source.member == "" {
				own(source.path, index)
			} else {
				members = append(members, zipMember{index, source})
			}
		}
	}
	if len(members) > 0 {
		tempRoot, err := os.MkdirTemp("", "cratebug-inspect-*")
		if err != nil {
			return err
		}
		tempDirs = append(tempDirs, tempRoot)
		byZip := map[string][]zipMember{}
		for _, member := range members {
			byZip[member.source.path] = append(byZip[member.source.path], member)
		}
		for zipPath, group := range byZip {
			archive, err := zip.OpenReader(zipPath)
			if err != nil {
				continue
			}
			for _, member := range group {
				rc, err := archive.Open(member.source.member)
				if err != nil {
					continue
				}
				dir := filepath.Join(tempRoot, fmt.Sprintf("bundle-%d", member.bundle))
				if err := os.MkdirAll(dir, 0o700); err == nil {
					dest := filepath.Join(dir, member.source.name)
					if out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
						_, _ = io.Copy(out, rc)
						out.Close()
						own(dest, member.bundle)
					}
				}
				rc.Close()
			}
			archive.Close()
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
