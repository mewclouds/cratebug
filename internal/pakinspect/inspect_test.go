package pakinspect_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"cratebug-viva/internal/pakinspect"
	"cratebug-viva/internal/pakinspect/paktest"
)

func TestClassifyCategory(t *testing.T) {
	for _, tc := range []struct {
		want  string
		paths []string
	}{
		{"Mesh", []string{"Characters/1032/Meshes/SK_Hero.uasset"}},
		{"Static Mesh", []string{"Marvel/Content/Marvel/Environment/SM_Rock.uasset"}},
		{"Texture", []string{"Characters/1032/Textures/T_Skin.uasset"}},
		{"VFX", []string{"Marvel/Content/Marvel/VFX/MI_Beam.uasset"}},
		{"Unknown", nil},
		{"Audio", []string{"WwiseAudio/Media/Sound.bnk"}},
		{"Audio", []string{"WwiseAudio/Media/Sound.bnk", "Textures/T_Skin.uasset"}},
		{"Mesh", []string{"WwiseAudio/Media/Sound.bnk", "Characters/SK_Hero.uasset"}},
		{"Movies", []string{"Marvel/Content/Marvel/Movies/Intro.bk2"}},
		{"UI", []string{"Marvel/Content/Marvel/UI/Textures/T_Icon.png"}},
		{"Blueprint", []string{"Characters/Hero_C"}},
		{"Text", []string{"Marvel/Content/Marvel/Data/StringTable/ST_Main.uasset"}},
	} {
		if got := pakinspect.ClassifyCategory(tc.paths); got != tc.want {
			t.Errorf("ClassifyCategory(%v) = %q, want %q", tc.paths, got, tc.want)
		}
	}
}

func TestInspectPakFormatsAndErrors(t *testing.T) {
	dir := t.TempDir()
	want := []string{"Marvel/Content/WwiseAudio/Media/Sound.bnk", "Marvel/Content/WwiseAudio/Events/Play.uasset"}

	plain := filepath.Join(dir, "plain.pak")
	paktest.WritePak(t, plain, want, false)

	encrypted := filepath.Join(dir, "encrypted.pak")
	paktest.WritePak(t, encrypted, want, true)

	empty := filepath.Join(dir, "empty.pak")
	paktest.WritePak(t, empty, nil, false)

	inherited := filepath.Join(dir, "inherited.pak")
	paktest.WritePakWithOffsets(t, inherited, []string{"Marvel/Content/Base.uasset"}, map[string]uint32{"Marvel/Content/Base.uasset": 0x80000000}, false)

	corrupt := filepath.Join(dir, "corrupt.pak")
	if err := os.WriteFile(corrupt, make([]byte, 221), 0o600); err != nil {
		t.Fatal(err)
	}

	truncated := filepath.Join(dir, "truncated.pak")
	if err := os.WriteFile(truncated, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}

	report, err := pakinspect.Inspect(context.Background(), []string{plain, encrypted, empty, inherited, corrupt, truncated})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Bundles) != 6 {
		t.Fatalf("got %d bundles, want 6", len(report.Bundles))
	}

	if b := report.Bundles[0]; b.Status != pakinspect.StatusInspected || b.Format != pakinspect.FormatPak || b.PakIndexEncrypted == nil || *b.PakIndexEncrypted || !slices.Equal(b.PakPaths, want) || b.Category != "Audio" {
		t.Fatalf("plain pak: %+v", b)
	}
	if b := report.Bundles[1]; b.Status != pakinspect.StatusInspected || b.PakIndexEncrypted == nil || !*b.PakIndexEncrypted || !slices.Equal(b.PakPaths, want) || b.Category != "Audio" {
		t.Fatalf("encrypted pak: %+v", b)
	}
	if b := report.Bundles[2]; b.Status != pakinspect.StatusUnknown || b.PakPaths == nil || len(b.PakPaths) != 0 || b.FormatEvidence != "unknown" {
		t.Fatalf("empty pak: %+v", b)
	}
	if b := report.Bundles[3]; b.Status != pakinspect.StatusError || b.PakPaths != nil || len(b.Issues) == 0 || !strings.Contains(b.Issues[0].Message, "inherited") {
		t.Fatalf("inherited pak: %+v", b)
	}
	if b := report.Bundles[4]; b.Status != pakinspect.StatusError || b.PakPaths != nil || len(b.Issues) == 0 || !strings.Contains(b.Issues[0].Message, "magic") {
		t.Fatalf("corrupt pak: %+v", b)
	}
	if b := report.Bundles[5]; b.Status != pakinspect.StatusError || b.PakPaths != nil {
		t.Fatalf("truncated pak: %+v", b)
	}
}

func TestInspectIoStorePlainObfuscatedEncryptedAndSigned(t *testing.T) {
	dir := t.TempDir()
	paths := []string{"Marvel/Content/Marvel/Characters/1054/1054301/Meshes/SK_1054.uasset"}
	repeatedMount := "../../../Marvel/Content/../../../"

	makeBundle := func(name, mount string, encrypted, encryptDir bool) []string {
		pak := filepath.Join(dir, name+".pak")
		utoc := filepath.Join(dir, name+".utoc")
		ucas := filepath.Join(dir, name+".ucas")
		paktest.WritePak(t, pak, nil, true)
		paktest.WriteUtoc(t, utoc, mount, paths, encrypted, encryptDir)
		if err := os.WriteFile(ucas, []byte("cas"), 0o600); err != nil {
			t.Fatal(err)
		}
		return []string{pak, utoc, ucas}
	}

	var all []string
	all = append(all, makeBundle("plain", repeatedMount, false, false)...)
	all = append(all, makeBundle("obfuscated", "../../../", true, false)...)
	all = append(all, makeBundle("encrypted", "../../../", true, true)...)

	// Signed container skips signature bytes before the directory index.
	signedPak := filepath.Join(dir, "signed.pak")
	signedUtoc := filepath.Join(dir, "signed.utoc")
	signedUcas := filepath.Join(dir, "signed.ucas")
	paktest.WritePak(t, signedPak, nil, false)
	tmpUtoc := filepath.Join(dir, "tmp-plain.utoc")
	paktest.WriteUtoc(t, tmpUtoc, "../../../", paths, false, false)
	raw, err := os.ReadFile(tmpUtoc)
	if err != nil {
		t.Fatal(err)
	}
	dirIndex := raw[144+12+10:]
	paktest.WriteRawUtoc(t, signedUtoc, 1, 0x04, 16, dirIndex)
	if err := os.WriteFile(signedUcas, []byte("cas"), 0o600); err != nil {
		t.Fatal(err)
	}
	all = append(all, signedPak, signedUtoc, signedUcas)

	// Cyclic directory index must terminate with an error rather than loop or stack-overflow.
	var cyclic bytes.Buffer
	_ = binary.Write(&cyclic, binary.LittleEndian, int32(4))
	cyclic.WriteString("../\x00")
	_ = binary.Write(&cyclic, binary.LittleEndian, int32(1))
	_ = binary.Write(&cyclic, binary.LittleEndian, uint32(0)) // name
	_ = binary.Write(&cyclic, binary.LittleEndian, uint32(0)) // firstChild points to self
	_ = binary.Write(&cyclic, binary.LittleEndian, uint32(0)) // nextSibling points to self
	_ = binary.Write(&cyclic, binary.LittleEndian, uint32(0)) // firstFile
	_ = binary.Write(&cyclic, binary.LittleEndian, int32(1))
	_ = binary.Write(&cyclic, binary.LittleEndian, uint32(0)) // name
	_ = binary.Write(&cyclic, binary.LittleEndian, uint32(0)) // nextFile points to self
	_ = binary.Write(&cyclic, binary.LittleEndian, uint32(0)) // userData
	_ = binary.Write(&cyclic, binary.LittleEndian, int32(1))
	_ = binary.Write(&cyclic, binary.LittleEndian, int32(2))
	cyclic.WriteString("a\x00")
	cycPak := filepath.Join(dir, "cyclic.pak")
	cycUtoc := filepath.Join(dir, "cyclic.utoc")
	cycUcas := filepath.Join(dir, "cyclic.ucas")
	paktest.WritePak(t, cycPak, nil, false)
	paktest.WriteRawUtoc(t, cycUtoc, 1, 0, 0, cyclic.Bytes())
	if err := os.WriteFile(cycUcas, []byte("cas"), 0o600); err != nil {
		t.Fatal(err)
	}
	all = append(all, cycPak, cycUtoc, cycUcas)

	report, err := pakinspect.Inspect(context.Background(), all)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Bundles) != 5 {
		t.Fatalf("got %d bundles, want 5", len(report.Bundles))
	}

	if b := report.Bundles[0]; b.Status != pakinspect.StatusInspected || b.IoStoreEncrypted == nil || *b.IoStoreEncrypted || !slices.Equal(b.IoStorePaths, paths) {
		t.Fatalf("plain repeated-mount iostore: %+v", b)
	}
	if b := report.Bundles[1]; b.Status != pakinspect.StatusInspected || b.IoStoreEncrypted == nil || !*b.IoStoreEncrypted || !slices.Equal(b.IoStorePaths, paths) {
		t.Fatalf("obfuscated iostore: %+v", b)
	}
	if b := report.Bundles[2]; b.Status != pakinspect.StatusInspected || b.IoStoreEncrypted == nil || !*b.IoStoreEncrypted || !slices.Equal(b.IoStorePaths, paths) {
		t.Fatalf("encrypted iostore: %+v", b)
	}
	if b := report.Bundles[3]; b.Status != pakinspect.StatusInspected || !slices.Equal(b.IoStorePaths, paths) {
		t.Fatalf("signed iostore: %+v", b)
	}
	// Cyclic directory index parses one entry safely and terminates.
	if b := report.Bundles[4]; b.Status != pakinspect.StatusInspected || len(b.IoStorePaths) != 1 {
		t.Fatalf("cyclic iostore: %+v", b)
	}
}

func TestInspectValidationAndRejection(t *testing.T) {
	if _, err := pakinspect.Inspect(context.Background(), []string{"relative.pak"}); err == nil {
		t.Fatal("expected error for relative path")
	}
	txt := filepath.Join(t.TempDir(), "readme.txt")
	report, err := pakinspect.Inspect(context.Background(), []string{txt})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Bundles) != 0 || len(report.RejectedFiles) != 1 || report.RejectedFiles[0].Code != "unsupported_file" {
		t.Fatalf("unexpected report: %+v", report)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := pakinspect.Inspect(ctx, nil); err == nil {
		t.Fatal("expected error for cancelled context")
	}
}
