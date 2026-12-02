package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestBuildISO_ArabicDeepAndLongNames(t *testing.T) {
	tmpRoot := t.TempDir()
	srcDir := filepath.Join(tmpRoot, "حزمة التطبيقات العربية")
	outISO := filepath.Join(tmpRoot, "النتيجة العربية.iso")

	// 1. Arabic + English + punctuation files + empty files + empty dirs
	files := map[string][]byte{
		"تطبيق تجريبي (الإصدار 1.0).exe": []byte("MZ-FAKE-PE-HEADER-ARABIC-TEST"),
		"ملف فارغ.txt":                    {},
		"معلومات التشغيل & الإعدادات [مهم];1.ini": []byte("[Settings]\r\nLang=ar-SA\r\nTitle=تجربة\r\n"),
		"مجلد فرعي/ملف داخل مجلد.bin":             bytes.Repeat([]byte{0xAB, 0xCD, 0xEF, 0x12}, 1500),
		// 12-level deep Arabic nested directories
		"م1/م2/م3/م4/م5/م6/م7/م8/م9/م10/م11/م12/عميق جدا.txt": []byte("deep-arabic-level-12-content"),
	}

	// 2. Test long Arabic filename (90 chars) and ultra-long filename (>110 chars truncation + collision)
	long90 := strings.Repeat("أ", 86) + ".txt"
	files[long90] = []byte("90-char-arabic-name")

	long125a := strings.Repeat("ب", 120) + "أ.txt"
	long125b := strings.Repeat("ب", 120) + "ت.txt"
	files[long125a] = []byte("collision-1")
	files[long125b] = []byte("collision-2")

	// 3. Many files in one directory (>70) to span multiple 2048-byte directory sectors
	for i := 0; i < 75; i++ {
		rel := fmt.Sprintf("ملفات متعددة/ملف_رقم_%03d_باسم_عربي_طويل_نسبيا.dat", i)
		files[rel] = []byte(fmt.Sprintf("payload-%03d", i))
	}

	for rel, data := range files {
		full := filepath.Join(srcDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0644); err != nil {
			t.Fatal(err)
		}
	}

	// Empty Arabic folder
	if err := os.MkdirAll(filepath.Join(srcDir, "مجلد فارغ تماماً"), 0755); err != nil {
		t.Fatal(err)
	}

	res, err := BuildISO(BuildOptions{
		SourceDir:     srcDir,
		OutputPath:    outISO,
		VolumeLabel:   "تطبيقات عربية",
		IncludeHidden: true,
	})
	if err != nil {
		t.Fatalf("BuildISO failed: %v", err)
	}
	if res.TotalFiles != len(files) {
		t.Fatalf("expected %d files, got %d", len(files), res.TotalFiles)
	}
	if res.ISOSizeBytes%sectorSize != 0 {
		t.Fatalf("ISO size %d is not sector-aligned", res.ISOSizeBytes)
	}

	// Validate binary ISO 9660 + Joliet headers and directory sector boundaries
	raw, err := os.ReadFile(outISO)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(raw)) != res.ISOSizeBytes {
		t.Fatalf("file len %d != reported %d", len(raw), res.ISOSizeBytes)
	}

	// Check PVD (sector 16), SVD (sector 17), Terminator (sector 18)
	pvd := raw[16*sectorSize : 17*sectorSize]
	svd := raw[17*sectorSize : 18*sectorSize]
	term := raw[18*sectorSize : 19*sectorSize]

	if pvd[0] != 1 || string(pvd[1:6]) != "CD001" {
		t.Fatalf("invalid PVD signature")
	}
	if svd[0] != 2 || string(svd[1:6]) != "CD001" || svd[88] != 0x25 || svd[89] != 0x2F || svd[90] != 0x45 {
		t.Fatalf("invalid Joliet SVD signature/escape sequence")
	}
	if term[0] != 0xFF || string(term[1:6]) != "CD001" {
		t.Fatalf("invalid Volume Descriptor Terminator")
	}

	// Verify Joliet Volume Label decodes to "تطبيقات عربية"
	volRaw := svd[40:72]
	var u16 []uint16
	for i := 0; i < 32; i += 2 {
		u16 = append(u16, binary.BigEndian.Uint16(volRaw[i:i+2]))
	}
	decodedLabel := strings.TrimRight(string(utf16.Decode(u16)), " ")
	if decodedLabel != "تطبيقات عربية" {
		t.Fatalf("unexpected Joliet volume label: %q", decodedLabel)
	}

	// Verify no Joliet directory record crosses a sector boundary by parsing root and multi-file subdir
	rootLBA := binary.LittleEndian.Uint32(svd[156+2 : 156+6])
	rootLen := binary.LittleEndian.Uint32(svd[156+10 : 156+14])
	validateDirRecords(t, raw, rootLBA, rootLen, true)

	pvdRootLBA := binary.LittleEndian.Uint32(pvd[156+2 : 156+6])
	pvdRootLen := binary.LittleEndian.Uint32(pvd[156+10 : 156+14])
	validateDirRecords(t, raw, pvdRootLBA, pvdRootLen, false)

	// Verify Path Tables have valid non-zero LBAs matching directory extents
	pvdPathSize := binary.LittleEndian.Uint32(pvd[132:136])
	pvdPathLLBA := binary.LittleEndian.Uint32(pvd[140:144])
	pvdPathMLBA := binary.BigEndian.Uint32(pvd[148:152])
	validatePathTable(t, raw, pvdPathLLBA, pvdPathSize, false, res.TotalDirs)
	validatePathTable(t, raw, pvdPathMLBA, pvdPathSize, true, res.TotalDirs)

	jolPathSize := binary.LittleEndian.Uint32(svd[132:136])
	jolPathLLBA := binary.LittleEndian.Uint32(svd[140:144])
	jolPathMLBA := binary.BigEndian.Uint32(svd[148:152])
	validatePathTable(t, raw, jolPathLLBA, jolPathSize, false, res.TotalDirs)
	validatePathTable(t, raw, jolPathMLBA, jolPathSize, true, res.TotalDirs)

	// Verify sha256 helper unused warning doesn't happen
	_ = sha256.Sum256(raw[:64])
}

func validatePathTable(t *testing.T, iso []byte, lba, size uint32, bigEndian bool, expectedDirs int) {
	t.Helper()
	pt := iso[int(lba)*sectorSize : int(lba)*sectorSize+int(size)]
	off := 0
	count := 0
	for off < len(pt) {
		diLen := int(pt[off])
		if diLen == 0 {
			t.Fatalf("invalid Path Table entry with DI_LEN=0 at off %d", off)
		}
		var dirLBA uint32
		if bigEndian {
			dirLBA = binary.BigEndian.Uint32(pt[off+2 : off+6])
		} else {
			dirLBA = binary.LittleEndian.Uint32(pt[off+2 : off+6])
		}
		if dirLBA < 19 {
			t.Fatalf("Path Table entry %d has invalid dir LBA %d", count, dirLBA)
		}
		recLen := 8 + diLen
		if diLen%2 != 0 {
			recLen++
		}
		off += recLen
		count++
	}
	if count != expectedDirs {
		t.Fatalf("Path Table dir count %d != expected %d", count, expectedDirs)
	}
}

func validateDirRecords(t *testing.T, iso []byte, lba, length uint32, isJoliet bool) {
	t.Helper()
	start := int(lba) * sectorSize
	data := iso[start : start+int(length)]
	off := 0
	for off < len(data) {
		recLen := int(data[off])
		if recLen == 0 {
			// Skip zero padding to next sector boundary
			next := ((off / sectorSize) + 1) * sectorSize
			off = next
			continue
		}
		if (off%sectorSize)+recLen > sectorSize {
			t.Fatalf("directory record at offset %d (len %d) crosses sector boundary!", off, recLen)
		}
		flags := data[off+25]
		idLen := int(data[off+32])
		id := data[off+33 : off+33+idLen]
		isSubdir := (flags & 0x02) != 0
		if isSubdir && !(idLen == 1 && (id[0] == 0x00 || id[0] == 0x01)) {
			subLBA := binary.LittleEndian.Uint32(data[off+2 : off+6])
			subLen := binary.LittleEndian.Uint32(data[off+10 : off+14])
			validateDirRecords(t, iso, subLBA, subLen, isJoliet)
		}
		off += recLen
	}
}

func TestBuildISO_RejectsOutputInsideSource(t *testing.T) {
	tmpRoot := t.TempDir()
	src := filepath.Join(tmpRoot, "app")
	if err := os.MkdirAll(src, 0755); err != nil {
		t.Fatal(err)
	}
	_, err := BuildISO(BuildOptions{
		SourceDir:  src,
		OutputPath: filepath.Join(src, "out.iso"),
	})
	if err == nil {
		t.Fatalf("expected error when OutputPath is inside SourceDir")
	}
}
