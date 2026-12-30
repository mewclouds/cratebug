package pakinspect

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	utocHeaderSize          = int64(144)
	utocMagic               = "-==--==--==--==-"
	utocVerPerfectHash      = 4
	utocVerPerfectHashOflow = 5
	ioFlagEncrypted         = byte(0x02)
	ioFlagSigned            = byte(0x04)
	dirIndexNone            = uint32(0xFFFFFFFF)
	maxDirIndexEntries      = 1_000_000
)

type ioChunkID struct {
	id        uint64
	index     uint16
	padding   byte
	chunkType byte
}

type utocHeader struct {
	version                        byte
	tocEntryCount                  uint32
	tocCompressedBlockEntryCount   uint32
	compressionMethodNameCount     uint32
	compressionMethodNameLength    uint32
	directoryIndexSize             uint32
	containerFlags                 byte
	tocChunkPerfectHashSeedsCount  uint32
	tocChunksWithoutPerfectHashCnt uint32
}

func readUtocHeader(file *os.File) (utocHeader, error) {
	var raw [utocHeaderSize]byte
	if _, err := file.ReadAt(raw[:], 0); err != nil {
		return utocHeader{}, fmt.Errorf("read IoStore TOC header: %w", err)
	}
	if !bytes.Equal(raw[:16], []byte(utocMagic)) {
		return utocHeader{}, errors.New("Invalid IoStore TOC magic.")
	}
	return utocHeader{
		version:                        raw[16],
		tocEntryCount:                  binary.LittleEndian.Uint32(raw[24:28]),
		tocCompressedBlockEntryCount:   binary.LittleEndian.Uint32(raw[28:32]),
		compressionMethodNameCount:     binary.LittleEndian.Uint32(raw[36:40]),
		compressionMethodNameLength:    binary.LittleEndian.Uint32(raw[40:44]),
		directoryIndexSize:             binary.LittleEndian.Uint32(raw[48:52]),
		containerFlags:                 raw[80],
		tocChunkPerfectHashSeedsCount:  binary.LittleEndian.Uint32(raw[84:88]),
		tocChunksWithoutPerfectHashCnt: binary.LittleEndian.Uint32(raw[96:100]),
	}, nil
}

func readUtocEncrypted(utocPath string) (bool, error) {
	file, err := os.Open(utocPath)
	if err != nil {
		return false, err
	}
	defer file.Close()
	header, err := readUtocHeader(file)
	if err != nil {
		return false, err
	}
	return (header.containerFlags & ioFlagEncrypted) != 0, nil
}

func advanceChecked(pos, fileSize int64, count, itemSize uint64, label string) (int64, error) {
	if pos < 0 || pos > fileSize {
		return 0, fmt.Errorf("%s out of bounds", label)
	}
	rem := uint64(fileSize - pos)
	if itemSize != 0 && count > rem/itemSize {
		return 0, fmt.Errorf("%s out of bounds", label)
	}
	return pos + int64(count*itemSize), nil
}

func readUtoc(utocPath string) ([]string, bool, error) {
	file, err := os.Open(utocPath)
	if err != nil {
		return nil, false, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, false, err
	}
	fileSize := info.Size()

	header, err := readUtocHeader(file)
	if err != nil {
		return nil, false, err
	}
	encrypted := (header.containerFlags & ioFlagEncrypted) != 0
	pos := utocHeaderSize

	chunkIDsEnd, err := advanceChecked(pos, fileSize, uint64(header.tocEntryCount), 12, "IoStore chunk IDs")
	if err != nil {
		return nil, encrypted, err
	}
	chunkBuf := make([]byte, int(chunkIDsEnd-pos))
	if len(chunkBuf) > 0 {
		if _, err := file.ReadAt(chunkBuf, pos); err != nil {
			return nil, encrypted, fmt.Errorf("read IoStore chunk IDs: %w", err)
		}
	}
	chunks := make([]ioChunkID, header.tocEntryCount)
	chunkIndex := make(map[ioChunkID]uint32, header.tocEntryCount)
	for i := range chunks {
		off := i * 12
		chunk := ioChunkID{
			id:        binary.LittleEndian.Uint64(chunkBuf[off : off+8]),
			index:     binary.LittleEndian.Uint16(chunkBuf[off+8 : off+10]),
			padding:   chunkBuf[off+10],
			chunkType: chunkBuf[off+11],
		}
		chunks[i] = chunk
		chunkIndex[chunk] = uint32(i)
	}
	pos = chunkIDsEnd

	// FIoOffsetAndLength (10 bytes per entry).
	pos, err = advanceChecked(pos, fileSize, uint64(header.tocEntryCount), 10, "IoStore chunk offsets")
	if err != nil {
		return nil, encrypted, err
	}

	if header.version >= utocVerPerfectHashOflow {
		pos, err = advanceChecked(pos, fileSize, uint64(header.tocChunkPerfectHashSeedsCount), 4, "IoStore perfect hash seeds")
		if err != nil {
			return nil, encrypted, err
		}
		pos, err = advanceChecked(pos, fileSize, uint64(header.tocChunksWithoutPerfectHashCnt), 4, "IoStore overflow hashes")
		if err != nil {
			return nil, encrypted, err
		}
	} else if header.version >= utocVerPerfectHash {
		pos, err = advanceChecked(pos, fileSize, uint64(header.tocChunkPerfectHashSeedsCount), 4, "IoStore perfect hash seeds")
		if err != nil {
			return nil, encrypted, err
		}
	}

	// FIoStoreTocCompressedBlockEntry (12 bytes per entry).
	pos, err = advanceChecked(pos, fileSize, uint64(header.tocCompressedBlockEntryCount), 12, "IoStore compression blocks")
	if err != nil {
		return nil, encrypted, err
	}

	// Compression method names.
	pos, err = advanceChecked(pos, fileSize, uint64(header.compressionMethodNameCount), uint64(header.compressionMethodNameLength), "IoStore compression methods")
	if err != nil {
		return nil, encrypted, err
	}

	if (header.containerFlags & ioFlagSigned) != 0 {
		sigEnd, err := advanceChecked(pos, fileSize, 1, 4, "IoStore signature size")
		if err != nil {
			return nil, encrypted, err
		}
		var sigBuf [4]byte
		if _, err := file.ReadAt(sigBuf[:], pos); err != nil {
			return nil, encrypted, fmt.Errorf("read IoStore signature size: %w", err)
		}
		sigSize := binary.LittleEndian.Uint32(sigBuf[:])
		pos = sigEnd
		pos, err = advanceChecked(pos, fileSize, uint64(sigSize), 2, "IoStore signatures")
		if err != nil {
			return nil, encrypted, err
		}
		pos, err = advanceChecked(pos, fileSize, uint64(header.tocCompressedBlockEntryCount), 20, "IoStore block signatures")
		if err != nil {
			return nil, encrypted, err
		}
	}

	fileMapRev := map[uint32]string{}
	if header.directoryIndexSize > 0 && uint64(header.directoryIndexSize) <= maxIndexBytes && pos <= fileSize && uint64(fileSize-pos) >= uint64(header.directoryIndexSize) {
		dirData := make([]byte, header.directoryIndexSize)
		if _, err := file.ReadAt(dirData, pos); err != nil {
			return nil, encrypted, fmt.Errorf("read IoStore directory index: %w", err)
		}

		// Try raw plaintext first (handles unencrypted and flag-only obfuscated containers).
		parsed := false
		if mountPoint, resolved, err := parseDirectoryIndex(dirData, len(chunks)); err == nil && len(resolved) > 0 && (strings.HasPrefix(mountPoint, "../") || strings.HasPrefix(mountPoint, "/")) {
			fileMapRev = resolved
			parsed = true
		}

		// Fall back to standard AES-256-ECB decryption when the Encrypted flag is set.
		if !parsed && encrypted {
			if decrypted, decErr := aesECBDecrypt(dirData, standardAESKey, false); decErr == nil {
				if _, resolved, err := parseDirectoryIndex(decrypted, len(chunks)); err == nil && len(resolved) > 0 {
					fileMapRev = resolved
				}
			}
		}
	}

	listing := []string{}
	for _, chunk := range chunks {
		idx := chunkIndex[chunk]
		if raw, ok := fileMapRev[idx]; ok {
			listing = append(listing, normalizePath(raw))
		}
	}
	if len(chunks) > 0 && len(listing) == 0 {
		return nil, encrypted, errors.New("No paths could be resolved from the IoStore directory index.")
	}
	return listing, encrypted, nil
}

type dirEntry struct {
	name        uint32
	firstChild  uint32
	nextSibling uint32
	firstFile   uint32
}

type fileEntry struct {
	name     uint32
	nextFile uint32
	userData uint32
}

func parseDirectoryIndex(data []byte, chunkCount int) (string, map[uint32]string, error) {
	r := bufReader{data: data}
	mountPoint, err := r.readFString()
	if err != nil {
		return "", nil, err
	}
	dirCount, err := r.readI32()
	if err != nil || dirCount < 0 || dirCount > maxDirIndexEntries {
		return "", nil, fmt.Errorf("invalid directory entry count: %d", dirCount)
	}
	if int64(dirCount)*16 > int64(r.remaining()) {
		return "", nil, io.ErrUnexpectedEOF
	}
	dirs := make([]dirEntry, dirCount)
	for i := range dirs {
		n, err := r.readU32()
		if err != nil {
			return "", nil, err
		}
		fc, err := r.readU32()
		if err != nil {
			return "", nil, err
		}
		ns, err := r.readU32()
		if err != nil {
			return "", nil, err
		}
		ff, err := r.readU32()
		if err != nil {
			return "", nil, err
		}
		dirs[i] = dirEntry{name: n, firstChild: fc, nextSibling: ns, firstFile: ff}
	}

	fileCount, err := r.readI32()
	if err != nil || fileCount < 0 || fileCount > maxDirIndexEntries {
		return "", nil, fmt.Errorf("invalid file entry count: %d", fileCount)
	}
	if int64(fileCount)*12 > int64(r.remaining()) {
		return "", nil, io.ErrUnexpectedEOF
	}
	files := make([]fileEntry, fileCount)
	for i := range files {
		n, err := r.readU32()
		if err != nil {
			return "", nil, err
		}
		nf, err := r.readU32()
		if err != nil {
			return "", nil, err
		}
		ud, err := r.readU32()
		if err != nil {
			return "", nil, err
		}
		files[i] = fileEntry{name: n, nextFile: nf, userData: ud}
	}

	stringCount, err := r.readI32()
	if err != nil || stringCount < 0 || stringCount > maxDirIndexEntries {
		return "", nil, fmt.Errorf("invalid string count: %d", stringCount)
	}
	if int64(stringCount)*4 > int64(r.remaining()) {
		return "", nil, io.ErrUnexpectedEOF
	}
	strTable := make([]string, stringCount)
	for i := range strTable {
		s, err := r.readFString()
		if err != nil {
			return "", nil, err
		}
		strTable[i] = s
	}

	fileMapRev := make(map[uint32]string, len(files))
	visitedDirs := make([]bool, len(dirs))
	visitedFiles := make([]bool, len(files))

	var walk func(dirIndex uint32, currentPath string)
	walk = func(dirIndex uint32, currentPath string) {
		if int(dirIndex) >= len(dirs) || visitedDirs[dirIndex] {
			return
		}
		visitedDirs[dirIndex] = true
		dir := dirs[dirIndex]

		for fi := dir.firstFile; fi != dirIndexNone && int(fi) < len(files); {
			if visitedFiles[fi] {
				break
			}
			visitedFiles[fi] = true
			entry := files[fi]
			fileName := ""
			if int(entry.name) < len(strTable) {
				fileName = strTable[entry.name]
			}
			fullPath := fileName
			if currentPath != "" {
				fullPath = currentPath + fileName
			}
			if int(entry.userData) < chunkCount {
				fileMapRev[entry.userData] = fullPath
			}
			fi = entry.nextFile
		}

		for ci := dir.firstChild; ci != dirIndexNone && int(ci) < len(dirs); {
			if visitedDirs[ci] {
				break
			}
			child := dirs[ci]
			dirName := ""
			if int(child.name) < len(strTable) {
				dirName = strTable[child.name]
			}
			childPath := dirName + "/"
			if currentPath != "" {
				childPath = currentPath + dirName + "/"
			}
			walk(ci, childPath)
			ci = child.nextSibling
		}
	}

	if len(dirs) > 0 {
		walk(0, mountPoint)
	}
	return mountPoint, fileMapRev, nil
}

// stripMountPrefix removes the mount prefix from an IoStore path, including a
// repeated prefix, by dropping everything through the last whole "../" segment.
func stripMountPrefix(path string) string {
	if path == "" {
		return ""
	}
	p := strings.ReplaceAll(path, `\`, "/")
	cut := 0
	for i := 0; i+2 < len(p); i++ {
		if p[i] == '.' && p[i+1] == '.' && p[i+2] == '/' && (i == 0 || p[i-1] == '/') {
			cut = i + 3
		}
	}
	return strings.TrimLeft(p[cut:], "/")
}

func normalizePath(path string) string {
	value := stripMountPrefix(path)
	lower := strings.ToLower(value)
	if strings.HasPrefix(lower, "/game/") {
		value = "Marvel/Content" + value[5:]
	} else if strings.HasPrefix(lower, "game/") {
		value = "Marvel/Content/" + value[5:]
	}
	return strings.TrimLeft(value, "/")
}
