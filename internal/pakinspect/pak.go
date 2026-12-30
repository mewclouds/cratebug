package pakinspect

import (
	"crypto/aes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf16"
)

const (
	pakMagic               = uint32(0x5A6F12E1)
	pakFooterSize          = int64(221)
	inheritFromBaseFlag    = uint32(0x80000000)
	maxIndexBytes          = uint64(64 << 20)
	maxDirectoryEntryCount = 1_000_000
	defaultAESKeyHex       = "0C263D8C22DCB085894899C3A3796383E9BF9DE0CBFB08C9BF2DEF2E84F29D74"
)

var (
	rivalsAESKey   = mustParseAESKey(defaultAESKeyHex, true)
	standardAESKey = mustParseAESKey(defaultAESKeyHex, false)
)

func mustParseAESKey(hexKey string, swapChunks bool) []byte {
	trimmed := strings.TrimPrefix(strings.TrimPrefix(hexKey, "0x"), "0X")
	key, err := hex.DecodeString(trimmed)
	if err != nil || len(key) != 32 {
		panic("pakinspect: invalid default AES key")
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

func aesECBDecrypt(data, key []byte, swapChunks bool) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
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
		block.Decrypt(out[i:i+aes.BlockSize], tmp[:])
		if swapChunks {
			reverse4ByteChunks(out[i : i+aes.BlockSize])
		}
	}
	return out, nil
}

type bufReader struct {
	data []byte
	pos  int
}

func (r *bufReader) remaining() int { return len(r.data) - r.pos }

func (r *bufReader) readBytes(n int) ([]byte, error) {
	if n < 0 || n > r.remaining() {
		return nil, io.ErrUnexpectedEOF
	}
	start := r.pos
	r.pos += n
	return r.data[start:r.pos], nil
}

func (r *bufReader) readU8() (byte, error) {
	b, err := r.readBytes(1)
	if err != nil {
		return 0, err
	}
	return b[0], nil
}

func (r *bufReader) readU32() (uint32, error) {
	b, err := r.readBytes(4)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(b), nil
}

func (r *bufReader) readI32() (int32, error) {
	v, err := r.readU32()
	return int32(v), err
}

func (r *bufReader) readU64() (uint64, error) {
	b, err := r.readBytes(8)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(b), nil
}

func (r *bufReader) readI64() (int64, error) {
	v, err := r.readU64()
	return int64(v), err
}

func (r *bufReader) skip(n int) error {
	if n < 0 || n > r.remaining() {
		return io.ErrUnexpectedEOF
	}
	r.pos += n
	return nil
}

func (r *bufReader) readFString() (string, error) {
	length, err := r.readI32()
	if err != nil {
		return "", err
	}
	if length == 0 {
		return "", nil
	}
	if length < 0 {
		charCount := -int64(length)
		if charCount > int64(r.remaining())/2 {
			return "", io.ErrUnexpectedEOF
		}
		raw, err := r.readBytes(int(charCount * 2))
		if err != nil {
			return "", err
		}
		units := make([]uint16, charCount)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(raw[i*2 : i*2+2])
		}
		s := string(utf16.Decode(units))
		if nul := strings.IndexByte(s, 0); nul >= 0 {
			s = s[:nul]
		}
		return s, nil
	}
	raw, err := r.readBytes(int(length))
	if err != nil {
		return "", err
	}
	s := string(raw)
	if nul := strings.IndexByte(s, 0); nul >= 0 {
		s = s[:nul]
	}
	return s, nil
}

func readPak(pakPath string) ([]string, bool, error) {
	file, err := os.Open(pakPath)
	if err != nil {
		return nil, false, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, false, err
	}
	fileSize := info.Size()
	if fileSize < pakFooterSize {
		return nil, false, errors.New("PAK file is smaller than the V11 footer")
	}

	var footer [pakFooterSize]byte
	if _, err := file.ReadAt(footer[:], fileSize-pakFooterSize); err != nil {
		return nil, false, fmt.Errorf("read PAK footer: %w", err)
	}
	encryptedIndex := footer[16] != 0
	magic := binary.LittleEndian.Uint32(footer[17:21])
	if magic != pakMagic {
		return nil, encryptedIndex, fmt.Errorf("invalid PAK magic: 0x%08X, expected 0x%08X", magic, pakMagic)
	}
	indexOffset := int64(binary.LittleEndian.Uint64(footer[25:33]))
	indexSize := binary.LittleEndian.Uint64(footer[33:41])

	rawIndex, err := readSection(file, fileSize, indexOffset, indexSize, "PAK index")
	if err != nil {
		return nil, encryptedIndex, err
	}
	indexData := rawIndex
	if encryptedIndex {
		indexData, err = aesECBDecrypt(rawIndex, rivalsAESKey, true)
		if err != nil {
			return nil, encryptedIndex, err
		}
	}

	paths, err := parsePakIndex(file, fileSize, indexData, encryptedIndex)
	if err != nil {
		return nil, encryptedIndex, err
	}
	return paths, encryptedIndex, nil
}

func readSection(file *os.File, fileSize, offset int64, size uint64, label string) ([]byte, error) {
	if offset < 0 || size > maxIndexBytes || offset > fileSize || uint64(fileSize-offset) < size {
		return nil, fmt.Errorf("%s out of bounds", label)
	}
	buf := make([]byte, int(size))
	if len(buf) == 0 {
		return buf, nil
	}
	if _, err := file.ReadAt(buf, offset); err != nil {
		return nil, fmt.Errorf("read %s: %w", label, err)
	}
	return buf, nil
}

func parsePakIndex(file *os.File, fileSize int64, indexData []byte, encryptedIndex bool) ([]string, error) {
	r := bufReader{data: indexData}
	if _, err := r.readFString(); err != nil {
		return nil, fmt.Errorf("read PAK mount point: %w", err)
	}
	if _, err := r.readU32(); err != nil { // recordCount
		return nil, fmt.Errorf("read PAK record count: %w", err)
	}
	if _, err := r.readU64(); err != nil { // pathHashSeed
		return nil, fmt.Errorf("read PAK path hash seed: %w", err)
	}

	hasPathHashIndex, err := r.readU32()
	if err != nil {
		return nil, fmt.Errorf("read PAK path hash index flag: %w", err)
	}
	if hasPathHashIndex != 0 {
		if err := r.skip(8 + 8 + 20); err != nil {
			return nil, fmt.Errorf("read PAK path hash index header: %w", err)
		}
	}

	hasFullDirectoryIndex, err := r.readU32()
	if err != nil {
		return nil, fmt.Errorf("read PAK directory index flag: %w", err)
	}
	var fdiOffset int64
	var fdiSize uint64
	if hasFullDirectoryIndex != 0 {
		fdiOffset, err = r.readI64()
		if err != nil {
			return nil, fmt.Errorf("read PAK directory index offset: %w", err)
		}
		fdiSize, err = r.readU64()
		if err != nil {
			return nil, fmt.Errorf("read PAK directory index size: %w", err)
		}
		if err := r.skip(20); err != nil { // SHA-1 hash
			return nil, fmt.Errorf("read PAK directory index hash: %w", err)
		}
	}

	encodedEntriesSize, err := r.readU32()
	if err != nil {
		return nil, fmt.Errorf("read PAK encoded entries size: %w", err)
	}
	encodedEntries, err := r.readBytes(int(encodedEntriesSize))
	if err != nil {
		return nil, fmt.Errorf("read PAK encoded entries: %w", err)
	}
	if _, err := r.readU32(); err != nil { // unusedFileCount
		return nil, fmt.Errorf("read PAK unused file count: %w", err)
	}

	paths := []string{}
	if hasFullDirectoryIndex == 0 || fdiSize == 0 {
		return paths, nil
	}

	rawFDI, err := readSection(file, fileSize, fdiOffset, fdiSize, "PAK directory index")
	if err != nil {
		return nil, err
	}
	fdiData := rawFDI
	if encryptedIndex {
		fdiData, err = aesECBDecrypt(rawFDI, rivalsAESKey, true)
		if err != nil {
			return nil, err
		}
	}

	fdi := bufReader{data: fdiData}
	dirCount, err := fdi.readU32()
	if err != nil {
		return nil, fmt.Errorf("read PAK directory count: %w", err)
	}
	if dirCount > maxDirectoryEntryCount {
		return nil, fmt.Errorf("invalid PAK directory count: %d", dirCount)
	}
	seen := map[string]bool{}
	for range dirCount {
		dir, err := fdi.readFString()
		if err != nil {
			return nil, fmt.Errorf("read PAK directory name: %w", err)
		}
		fileCount, err := fdi.readU32()
		if err != nil {
			return nil, fmt.Errorf("read PAK file count: %w", err)
		}
		if fileCount > maxDirectoryEntryCount {
			return nil, fmt.Errorf("invalid PAK file count: %d", fileCount)
		}
		for range fileCount {
			name, err := fdi.readFString()
			if err != nil {
				return nil, fmt.Errorf("read PAK file name: %w", err)
			}
			encodedOffset, err := fdi.readU32()
			if err != nil {
				return nil, fmt.Errorf("read PAK entry offset: %w", err)
			}
			if (encodedOffset & inheritFromBaseFlag) != 0 {
				return nil, errors.New("PAK contains inherited entries that cannot be listed completely.")
			}
			if err := validateEncodedEntry(encodedEntries, encodedOffset); err != nil {
				return nil, fmt.Errorf("parse PAK entry %q: %w", dir+name, err)
			}
			fullPath := dir + name
			if !seen[fullPath] {
				seen[fullPath] = true
				paths = append(paths, fullPath)
			}
		}
	}
	return paths, nil
}

func validateEncodedEntry(data []byte, offset uint32) error {
	if uint64(offset) >= uint64(len(data)) {
		return io.ErrUnexpectedEOF
	}
	r := bufReader{data: data[offset:]}
	bits, err := r.readU32()
	if err != nil {
		return err
	}
	compressionSlot := (bits >> 23) & 0x3F
	isEncrypted := (bits & (1 << 22)) != 0
	compressionBlockCount := (bits >> 6) & 0xFFFF
	compressionBlockSizeRaw := bits & 0x3F
	if compressionBlockSizeRaw == 0x3F {
		if _, err := r.readU32(); err != nil {
			return err
		}
	}
	isOffsetSafe := (bits & (1 << 31)) != 0
	isUncompressedSizeSafe := (bits & (1 << 30)) != 0
	isSizeSafe := (bits & (1 << 29)) != 0
	if isOffsetSafe {
		if _, err := r.readU32(); err != nil {
			return err
		}
	} else {
		if _, err := r.readU64(); err != nil {
			return err
		}
	}
	if isUncompressedSizeSafe {
		if _, err := r.readU32(); err != nil {
			return err
		}
	} else {
		if _, err := r.readU64(); err != nil {
			return err
		}
	}
	if compressionSlot > 0 {
		if isSizeSafe {
			if _, err := r.readU32(); err != nil {
				return err
			}
		} else {
			if _, err := r.readU64(); err != nil {
				return err
			}
		}
	}
	if compressionBlockCount > 0 && !(compressionBlockCount == 1 && !isEncrypted) {
		if err := r.skip(int(compressionBlockCount) * 4); err != nil {
			return err
		}
	}
	return nil
}
