// Package paktest builds synthetic PAK and IoStore fixtures for tests.
package paktest

import (
	"bytes"
	"crypto/aes"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	pakMagic         = uint32(0x5A6F12E1)
	pakVersion       = int32(11)
	utocMagic        = "-==--==--==--==-"
	utocVersion      = byte(5)
	defaultAESKeyHex = "0C263D8C22DCB085894899C3A3796383E9BF9DE0CBFB08C9BF2DEF2E84F29D74"
)

func parseAESKey(swapChunks bool) []byte {
	key, err := hex.DecodeString(defaultAESKeyHex)
	if err != nil {
		panic(err)
	}
	if swapChunks {
		reverse4ByteChunks(key)
	}
	return key
}

func reverse4ByteChunks(data []byte) {
	for i := 0; i+3 < len(data); i += 4 {
		data[i], data[i+1], data[i+2], data[i+3] = data[i+3], data[i+2], data[i+1], data[i]
	}
}

// EncryptAESECB encrypts data with AES-256-ECB (optionally using Rivals'
// 4-byte chunk reversal before and after each block).
func EncryptAESECB(data []byte, swapChunks bool) []byte {
	block, err := aes.NewCipher(parseAESKey(swapChunks))
	if err != nil {
		panic(err)
	}
	paddedLen := (len(data) + aes.BlockSize - 1) &^ (aes.BlockSize - 1)
	out := make([]byte, paddedLen)
	copy(out, data)
	var tmp [aes.BlockSize]byte
	for i := 0; i < paddedLen; i += aes.BlockSize {
		copy(tmp[:], out[i:i+aes.BlockSize])
		if swapChunks {
			reverse4ByteChunks(tmp[:])
		}
		block.Encrypt(out[i:i+aes.BlockSize], tmp[:])
		if swapChunks {
			reverse4ByteChunks(out[i : i+aes.BlockSize])
		}
	}
	return out
}

func writeFString(buf *bytes.Buffer, s string) {
	if s == "" {
		_ = binary.Write(buf, binary.LittleEndian, int32(0))
		return
	}
	_ = binary.Write(buf, binary.LittleEndian, int32(len(s)+1))
	buf.WriteString(s)
	buf.WriteByte(0)
}

func writeEncodedEntry(buf *bytes.Buffer, offset uint64, size uint64) uint32 {
	entryOffset := uint32(buf.Len())
	// Bits: offsetSafe (31) | uncompressedSafe (30) | compressionSlot=0 | notEncrypted | blockCount=0 | blockSize=0
	bits := uint32((1 << 31) | (1 << 30))
	_ = binary.Write(buf, binary.LittleEndian, bits)
	_ = binary.Write(buf, binary.LittleEndian, uint32(offset))
	_ = binary.Write(buf, binary.LittleEndian, uint32(size))
	return entryOffset
}

// WritePak writes a valid V11 .pak file listing files, optionally encrypting
// the primary and directory indexes with Marvel Rivals' byte-swapped AES-256-ECB.
func WritePak(t *testing.T, path string, files []string, encryptIndex bool) {
	t.Helper()
	WritePakWithOffsets(t, path, files, nil, encryptIndex)
}

// WritePakWithOffsets writes a V11 .pak where optional encodedOffsetOverrides
// can inject values such as the 0x80000000 inherited-entry sentinel.
func WritePakWithOffsets(t *testing.T, path string, files []string, encodedOffsetOverrides map[string]uint32, encryptIndex bool) {
	t.Helper()
	var pak bytes.Buffer

	var encoded bytes.Buffer
	dirs := map[string][]struct {
		name   string
		offset uint32
	}{}
	var dirOrder []string
	for _, full := range files {
		norm := strings.ReplaceAll(full, `\`, "/")
		slash := strings.LastIndexByte(norm, '/')
		dir, name := "", norm
		if slash >= 0 {
			dir, name = norm[:slash+1], norm[slash+1:]
		}
		var off uint32
		if override, ok := encodedOffsetOverrides[full]; ok {
			off = override
		} else {
			off = writeEncodedEntry(&encoded, 0, 0)
		}
		if _, exists := dirs[dir]; !exists {
			dirOrder = append(dirOrder, dir)
		}
		dirs[dir] = append(dirs[dir], struct {
			name   string
			offset uint32
		}{name: name, offset: off})
	}

	var fdi bytes.Buffer
	hasFDI := uint32(0)
	fdiOffset := int64(0)
	var fdiBytes []byte
	var fdiHash [20]byte
	if len(files) > 0 {
		hasFDI = 1
		_ = binary.Write(&fdi, binary.LittleEndian, uint32(len(dirOrder)))
		for _, dir := range dirOrder {
			writeFString(&fdi, dir)
			items := dirs[dir]
			_ = binary.Write(&fdi, binary.LittleEndian, uint32(len(items)))
			for _, item := range items {
				writeFString(&fdi, item.name)
				_ = binary.Write(&fdi, binary.LittleEndian, item.offset)
			}
		}
		fdiBytes = fdi.Bytes()
		fdiHash = sha1.Sum(fdiBytes)
		if encryptIndex {
			fdiBytes = EncryptAESECB(fdiBytes, true)
		}
		fdiOffset = int64(pak.Len())
		pak.Write(fdiBytes)
	}

	var index bytes.Buffer
	writeFString(&index, "../../../")
	_ = binary.Write(&index, binary.LittleEndian, uint32(len(files))) // recordCount
	_ = binary.Write(&index, binary.LittleEndian, uint64(0))          // pathHashSeed
	_ = binary.Write(&index, binary.LittleEndian, uint32(0))          // hasPathHashIndex
	_ = binary.Write(&index, binary.LittleEndian, hasFDI)
	if hasFDI != 0 {
		_ = binary.Write(&index, binary.LittleEndian, fdiOffset)
		_ = binary.Write(&index, binary.LittleEndian, uint64(len(fdiBytes)))
		index.Write(fdiHash[:])
	}
	_ = binary.Write(&index, binary.LittleEndian, uint32(encoded.Len()))
	index.Write(encoded.Bytes())
	_ = binary.Write(&index, binary.LittleEndian, uint32(0)) // unusedFileCount

	indexBytes := index.Bytes()
	indexHash := sha1.Sum(indexBytes)
	if encryptIndex {
		indexBytes = EncryptAESECB(indexBytes, true)
	}
	indexOffset := int64(pak.Len())
	pak.Write(indexBytes)

	var footer [221]byte
	if encryptIndex {
		footer[16] = 1
	}
	binary.LittleEndian.PutUint32(footer[17:21], pakMagic)
	binary.LittleEndian.PutUint32(footer[21:25], uint32(pakVersion))
	binary.LittleEndian.PutUint64(footer[25:33], uint64(indexOffset))
	binary.LittleEndian.PutUint64(footer[33:41], uint64(len(indexBytes)))
	copy(footer[41:61], indexHash[:])
	pak.Write(footer[:])

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, pak.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// WriteUtoc writes a valid V5 .utoc file with the supplied chunk paths.
// When encrypted is true, containerFlags gets bit 0x02. When
// encryptDirectoryIndex is also true, the directory index is encrypted with
// standard AES-256-ECB (no 4-byte chunk reversal).
func WriteUtoc(t *testing.T, path, mountPoint string, filePaths []string, encrypted, encryptDirectoryIndex bool) {
	t.Helper()
	dirIndex := buildDirectoryIndex(mountPoint, filePaths)
	flags := byte(0)
	if encrypted {
		flags |= 0x02
	}
	if encryptDirectoryIndex {
		dirIndex = EncryptAESECB(dirIndex, false)
	}
	WriteRawUtoc(t, path, len(filePaths), flags, 0, dirIndex)
}

// WriteRawUtoc writes a V5 .utoc with explicit flags, optional signed-container
// padding, and raw directory index bytes.
func WriteRawUtoc(t *testing.T, path string, entryCount int, flags byte, sigSize uint32, dirIndex []byte) {
	t.Helper()
	var buf bytes.Buffer
	var header [144]byte
	copy(header[0:16], utocMagic)
	header[16] = utocVersion
	binary.LittleEndian.PutUint32(header[20:24], 144)
	binary.LittleEndian.PutUint32(header[24:28], uint32(entryCount))
	binary.LittleEndian.PutUint32(header[32:36], 12)
	binary.LittleEndian.PutUint32(header[40:44], 32)
	binary.LittleEndian.PutUint32(header[44:48], 0x20000)
	binary.LittleEndian.PutUint32(header[48:52], uint32(len(dirIndex)))
	binary.LittleEndian.PutUint32(header[52:56], 1)
	header[80] = flags
	binary.LittleEndian.PutUint64(header[88:96], ^uint64(0))
	buf.Write(header[:])

	// Chunk IDs (12 bytes each).
	for i := range entryCount {
		var id [12]byte
		binary.LittleEndian.PutUint64(id[0:8], uint64(i+1))
		id[11] = 1
		buf.Write(id[:])
	}
	// Offset/length pairs (10 bytes each).
	buf.Write(make([]byte, entryCount*10))
	// Optional signature block.
	if (flags & 0x04) != 0 {
		_ = binary.Write(&buf, binary.LittleEndian, sigSize)
		buf.Write(make([]byte, int(sigSize)*2))
	}
	buf.Write(dirIndex)

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func buildDirectoryIndex(mountPoint string, filePaths []string) []byte {
	const none = uint32(0xFFFFFFFF)
	type dirNode struct {
		name        uint32
		firstChild  uint32
		nextSibling uint32
		firstFile   uint32
	}
	type fileNode struct {
		name     uint32
		nextFile uint32
		userData uint32
	}

	strIndex := map[string]uint32{}
	var stringsTable []string
	intern := func(s string) uint32 {
		if idx, ok := strIndex[s]; ok {
			return idx
		}
		idx := uint32(len(stringsTable))
		stringsTable = append(stringsTable, s)
		strIndex[s] = idx
		return idx
	}

	dirs := []dirNode{{name: none, firstChild: none, nextSibling: none, firstFile: none}}
	dirChildren := map[string]uint32{"": 0}
	var files []fileNode

	ensureDir := func(segments []string) uint32 {
		cur := uint32(0)
		key := ""
		for _, seg := range segments {
			nextKey := key + "/" + seg
			if id, ok := dirChildren[nextKey]; ok {
				cur = id
				key = nextKey
				continue
			}
			id := uint32(len(dirs))
			dirs = append(dirs, dirNode{
				name:        intern(seg),
				firstChild:  none,
				nextSibling: dirs[cur].firstChild,
				firstFile:   none,
			})
			dirs[cur].firstChild = id
			dirChildren[nextKey] = id
			cur = id
			key = nextKey
		}
		return cur
	}

	for i, raw := range filePaths {
		norm := strings.ReplaceAll(raw, `\`, "/")
		parts := strings.Split(norm, "/")
		dirID := ensureDir(parts[:len(parts)-1])
		fileID := uint32(len(files))
		files = append(files, fileNode{
			name:     intern(parts[len(parts)-1]),
			nextFile: dirs[dirID].firstFile,
			userData: uint32(i),
		})
		dirs[dirID].firstFile = fileID
	}

	var buf bytes.Buffer
	writeFString(&buf, mountPoint)
	_ = binary.Write(&buf, binary.LittleEndian, int32(len(dirs)))
	for _, d := range dirs {
		_ = binary.Write(&buf, binary.LittleEndian, d.name)
		_ = binary.Write(&buf, binary.LittleEndian, d.firstChild)
		_ = binary.Write(&buf, binary.LittleEndian, d.nextSibling)
		_ = binary.Write(&buf, binary.LittleEndian, d.firstFile)
	}
	_ = binary.Write(&buf, binary.LittleEndian, int32(len(files)))
	for _, f := range files {
		_ = binary.Write(&buf, binary.LittleEndian, f.name)
		_ = binary.Write(&buf, binary.LittleEndian, f.nextFile)
		_ = binary.Write(&buf, binary.LittleEndian, f.userData)
	}
	_ = binary.Write(&buf, binary.LittleEndian, int32(len(stringsTable)))
	for _, s := range stringsTable {
		writeFString(&buf, s)
	}
	return buf.Bytes()
}

// WriteFixtureSuite creates an isolated 11-folder synthetic mod library
// matching the layout used by the end-to-end and inspection tests.
func WriteFixtureSuite(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	phoenixMesh := []string{"Marvel/Content/Marvel/Characters/1054/1054301/Meshes/SK_1054.uasset"}
	envMesh := []string{"Marvel/Content/Marvel/Environment/SM_Rock.uasset"}
	audioPath := []string{"Marvel/Content/WwiseAudio/Media/Sound.bnk"}

	writeFile := func(rel string, data []byte) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeIoStore := func(folder, stem string, primaryExt string, encrypted, encryptDir bool) {
		WritePak(t, filepath.Join(root, folder, stem+primaryExt), nil, true)
		WriteUtoc(t, filepath.Join(root, folder, stem+".utoc"), "../../../", phoenixMesh, encrypted, encryptDir)
		writeFile(filepath.Join(folder, stem+".ucas"), []byte("cas-payload"))
	}

	// 01-complete: enabled IoStore, Phoenix / Ice Phoenix Mesh (conflict 1)
	writeIoStore("01-complete", "PhoenixSkin_9999999_P", ".pak", false, false)

	// 02-missing-ucas: enabled IoStore missing .ucas (named Ice Phoenix for search parity)
	WritePak(t, filepath.Join(root, "02-missing-ucas", "Ice Phoenix_9999999_P.pak"), nil, true)
	WriteUtoc(t, filepath.Join(root, "02-missing-ucas", "Ice Phoenix_9999999_P.utoc"), "../../../", phoenixMesh, false, false)

	// 03-missing-utoc: enabled IoStore missing .utoc
	WritePak(t, filepath.Join(root, "03-missing-utoc", "MissingUtoc_9999999_P.pak"), nil, true)
	writeFile(filepath.Join("03-missing-utoc", "MissingUtoc_9999999_P.ucas"), []byte("cas-payload"))

	// 04-missing-pak: orphaned .utoc + .ucas
	WriteUtoc(t, filepath.Join(root, "04-missing-pak", "MissingPak_9999999_P.utoc"), "../../../", envMesh, false, false)
	writeFile(filepath.Join("04-missing-pak", "MissingPak_9999999_P.ucas"), []byte("cas-payload"))

	// 05-pak-only: empty .pak only (format unknown)
	WritePak(t, filepath.Join(root, "05-pak-only", "EmptyOnly_9999999_P.pak"), nil, false)

	// 06-utoc-only: orphaned .utoc only
	WriteUtoc(t, filepath.Join(root, "06-utoc-only", "UtocOnly_9999999_P.utoc"), "../../../", envMesh, false, false)

	// 07-disabled: disabled IoStore, Phoenix / Ice Phoenix Mesh
	writeIoStore("07-disabled", "DisabledPhoenix_9999999_P", ".pak_crateoff", false, false)

	// 08-ambiguous: two primaries sharing the same stem (conflict 2 on enabled entry)
	WritePak(t, filepath.Join(root, "08-ambiguous", "AmbiguousPhoenix_9999999_P.pak"), nil, true)
	WritePak(t, filepath.Join(root, "08-ambiguous", "AmbiguousPhoenix_9999999_P.pak_crateoff"), nil, true)
	WriteUtoc(t, filepath.Join(root, "08-ambiguous", "AmbiguousPhoenix_9999999_P.utoc"), "../../../", phoenixMesh, false, false)
	writeFile(filepath.Join("08-ambiguous", "AmbiguousPhoenix_9999999_P.ucas"), []byte("cas-payload"))

	// 09-classic: classic PAK audio mod
	WritePak(t, filepath.Join(root, "09-classic", "ClassicAudio_9999999_P.pak"), audioPath, true)

	// 10-encrypted: truly AES-256-ECB encrypted IoStore, Phoenix / Ice Phoenix Mesh (conflict 3)
	writeIoStore("10-encrypted", "EncryptedPhoenix_9999999_P", ".pak", true, true)

	// 11-corrupt: unreadable files with invalid magic
	writeFile(filepath.Join("11-corrupt", "Broken_9999999_P.pak"), []byte("not a pak"))
	writeFile(filepath.Join("11-corrupt", "Broken_9999999_P.utoc"), []byte("not a utoc"))
	writeFile(filepath.Join("11-corrupt", "Broken_9999999_P.ucas"), []byte("not a ucas"))

	return root
}
