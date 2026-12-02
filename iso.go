package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
)

const (
	sectorSize    = 2048
	maxExtentSize = uint64(0xFFFFF800) // Largest sector-aligned size fitting in uint32 (4,294,965,248 bytes)
	maxJolietU16  = 110                // Max UTF-16 code units fitting in a 255-byte Directory Record (33 + 220 + 1 <= 254)
	maxDirsCount  = 65535              // Path Table parent directory index is uint16
	ioBufSize     = 4 * 1024 * 1024    // 4 MiB sequential write buffer
)

var ErrCanceled = errors.New("تم إلغاء العملية من قبل المستخدم")

// ProgressInfo describes real-time ISO generation progress.
type ProgressInfo struct {
	Phase          string // "scan" or "write"
	FilesProcessed int
	TotalFiles     int
	BytesWritten   int64
	TotalBytes     int64
	CurrentItem    string
}

// BuildOptions configures ISO creation.
type BuildOptions struct {
	SourceDir     string
	OutputPath    string
	VolumeLabel   string
	IncludeHidden bool
	OnProgress    func(ProgressInfo)
	Cancel        <-chan struct{}
}

// BuildResult summarizes the generated ISO image.
type BuildResult struct {
	OutputPath   string
	TotalFiles   int
	TotalDirs    int
	TotalBytes   int64
	ISOSizeBytes int64
	VolumeLabel  string
}

type isoEntry struct {
	isDir       bool
	srcPath     string
	origName    string
	size        int64
	modTime     time.Time
	pvdName     string // e.g. "DIR_1" or "FILE_1.EXE;1"
	pvdBase     string // uppercase base for sorting
	pvdExt      string // uppercase ext for sorting
	jolietBytes []byte // UTF-16BE bytes (even length, no ;1 suffix)
	jolietU16   []uint16

	// Directory-only fields
	parent      *isoEntry
	children    []*isoEntry
	pvdDirIndex uint16 // 1-based BFS index for PVD Path Table
	jolDirIndex uint16 // 1-based BFS index for Joliet Path Table
	pvdDirSize  uint32
	pvdDirLBA   uint32
	jolDirSize  uint32
	jolDirLBA   uint32

	// File-only fields
	dataLBA uint32
}

// BuildISO scans SourceDir and writes a valid ISO 9660 + Joliet (UCS-2 Level 3) image to OutputPath.
func BuildISO(opts BuildOptions) (*BuildResult, error) {
	if isCanceled(opts.Cancel) {
		return nil, ErrCanceled
	}
	if strings.TrimSpace(opts.SourceDir) == "" {
		return nil, errors.New("يرجى اختيار المجلد المصدر أولاً")
	}
	if strings.TrimSpace(opts.OutputPath) == "" {
		return nil, errors.New("يرجى تحديد مسار حفظ ملف الأيزو")
	}

	srcAbs, err := filepath.Abs(filepath.Clean(opts.SourceDir))
	if err != nil {
		return nil, fmt.Errorf("مسار المجلد المصدر غير صالح: %w", err)
	}
	srcInfo, err := os.Stat(toWinLongPath(srcAbs))
	if err != nil {
		return nil, fmt.Errorf("تعذر الوصول إلى المجلد المصدر: %w", err)
	}
	if !srcInfo.IsDir() {
		return nil, errors.New("المسار المحدد ليس مجلداً")
	}

	outAbs, err := filepath.Abs(filepath.Clean(opts.OutputPath))
	if err != nil {
		return nil, fmt.Errorf("مسار الحفظ غير صالح: %w", err)
	}
	if !strings.EqualFold(filepath.Ext(outAbs), ".iso") {
		outAbs += ".iso"
	}

	if isSubPath(outAbs, srcAbs) {
		return nil, errors.New("لا يمكن حفظ ملف الأيزو داخل نفس المجلد المضغوط؛ اختر مجلداً آخر لحفظ الملف")
	}

	volLabel := strings.TrimSpace(opts.VolumeLabel)
	if volLabel == "" {
		volLabel = filepath.Base(srcAbs)
	}
	if volLabel == "" || volLabel == "." || volLabel == `\` {
		volLabel = "ISO_ARCHIVE"
	}

	// Phase 1: Scan source tree
	root := &isoEntry{
		isDir:    true,
		srcPath:  srcAbs,
		origName: "",
		modTime:  srcInfo.ModTime(),
	}
	root.parent = root

	var files []*isoEntry
	var allDirs []*isoEntry
	var totalBytes int64

	if err := scanDirectory(root, &files, &allDirs, &totalBytes, opts); err != nil {
		return nil, err
	}
	if len(allDirs) > maxDirsCount {
		return nil, fmt.Errorf("عدد المجلدات (%d) يتجاوز الحد الأقصى المسموح به في ISO 9660 (%d)", len(allDirs), maxDirsCount)
	}

	// Phase 2: Assign unique PVD & Joliet names inside each directory
	for _, d := range allDirs {
		assignNames(d)
	}

	// Build BFS directory lists sorted independently in PVD and Joliet order
	pvdDirs := buildBFSOrder(root, false)
	jolDirs := buildBFSOrder(root, true)
	if len(pvdDirs) > maxDirsCount || len(jolDirs) > maxDirsCount {
		return nil, fmt.Errorf("عدد المجلدات (%d) يتجاوز الحد الأقصى المسموح به (%d)", len(pvdDirs), maxDirsCount)
	}
	for i, d := range pvdDirs {
		d.pvdDirIndex = uint16(i + 1)
	}
	for i, d := range jolDirs {
		d.jolDirIndex = uint16(i + 1)
	}

	// Phase 3: Compute directory sizes and Path Table sizes
	pvdPathTableSize := uint32(len(buildPathTable(pvdDirs, false, false)))
	jolPathTableSize := uint32(len(buildPathTable(jolDirs, true, false)))

	for _, d := range pvdDirs {
		d.pvdDirSize = measureDirSize(d, false)
	}
	for _, d := range jolDirs {
		d.jolDirSize = measureDirSize(d, true)
	}

	// Phase 4: Assign LBAs sequentially (using uint64 accumulator to detect >8 TiB overflow)
	curLBA64 := uint64(19) // 0..15 system area, 16 PVD, 17 SVD, 18 terminator
	allocSectors := func(n uint32) uint32 {
		lba := uint32(curLBA64)
		curLBA64 += uint64(n)
		return lba
	}

	pvdPathLLBA := allocSectors(sectorsForBytes(uint64(pvdPathTableSize)))
	pvdPathMLBA := allocSectors(sectorsForBytes(uint64(pvdPathTableSize)))
	jolPathLLBA := allocSectors(sectorsForBytes(uint64(jolPathTableSize)))
	jolPathMLBA := allocSectors(sectorsForBytes(uint64(jolPathTableSize)))

	for _, d := range pvdDirs {
		d.pvdDirLBA = allocSectors(sectorsForBytes(uint64(d.pvdDirSize)))
	}
	for _, d := range jolDirs {
		d.jolDirLBA = allocSectors(sectorsForBytes(uint64(d.jolDirSize)))
	}

	// File data LBAs (ordered sequentially for optimal streaming)
	for _, f := range files {
		if f.size == 0 {
			f.dataLBA = 0
			continue
		}
		f.dataLBA = allocSectors(sectorsForBytes(uint64(f.size)))
	}
	if curLBA64 > 0xFFFFFFFF {
		return nil, errors.New("الحجم الإجمالي لملف الأيزو يتجاوز الحد الأقصى المدعوم في ISO 9660 (8 تيرابايت)")
	}
	totalSectors := uint32(curLBA64)

	// Ensure output parent directory exists
	outParent := filepath.Dir(outAbs)
	if err := os.MkdirAll(toWinLongPath(outParent), 0755); err != nil {
		return nil, fmt.Errorf("تعذر إنشاء مجلد الحفظ: %w", err)
	}

	// Write to temporary file first, then rename atomically
	tmpPath := outAbs + ".tmp"
	outFile, err := os.OpenFile(toWinLongPath(tmpPath), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return nil, fmt.Errorf("تعذر إنشاء ملف الأيزو: %w", err)
	}

	cleanupTmp := true
	defer func() {
		if outFile != nil {
			_ = outFile.Close()
		}
		if cleanupTmp {
			_ = os.Remove(toWinLongPath(tmpPath))
		}
	}()

	bw := bufio.NewWriterSize(outFile, ioBufSize)
	now := time.Now()

	// 1. System Area (16 sectors = 32768 zero bytes)
	zeroSector := make([]byte, sectorSize)
	for i := 0; i < 16; i++ {
		if _, err := bw.Write(zeroSector); err != nil {
			return nil, fmt.Errorf("خطأ أثناء الكتابة: %w", err)
		}
	}

	// 2. PVD (Sector 16)
	pvdSector := buildVolumeDescriptor(volumeDescParams{
		isJoliet:      false,
		volLabel:      volLabel,
		totalSectors:  totalSectors,
		pathTableSize: pvdPathTableSize,
		pathTableLLBA: pvdPathLLBA,
		pathTableMLBA: pvdPathMLBA,
		root:          root,
		now:           now,
	})
	if _, err := bw.Write(pvdSector); err != nil {
		return nil, fmt.Errorf("خطأ أثناء كتابة PVD: %w", err)
	}

	// 3. Joliet SVD (Sector 17)
	svdSector := buildVolumeDescriptor(volumeDescParams{
		isJoliet:      true,
		volLabel:      volLabel,
		totalSectors:  totalSectors,
		pathTableSize: jolPathTableSize,
		pathTableLLBA: jolPathLLBA,
		pathTableMLBA: jolPathMLBA,
		root:          root,
		now:           now,
	})
	if _, err := bw.Write(svdSector); err != nil {
		return nil, fmt.Errorf("خطأ أثناء كتابة SVD: %w", err)
	}

	// 4. Volume Descriptor Set Terminator (Sector 18)
	termSector := make([]byte, sectorSize)
	termSector[0] = 0xFF
	copy(termSector[1:6], "CD001")
	termSector[6] = 1
	if _, err := bw.Write(termSector); err != nil {
		return nil, fmt.Errorf("خطأ أثناء كتابة Terminator: %w", err)
	}

	// 5. Path Tables (rebuilt now that all directory LBAs are assigned)
	if err := writePadded(bw, buildPathTable(pvdDirs, false, false)); err != nil {
		return nil, err
	}
	if err := writePadded(bw, buildPathTable(pvdDirs, false, true)); err != nil {
		return nil, err
	}
	if err := writePadded(bw, buildPathTable(jolDirs, true, false)); err != nil {
		return nil, err
	}
	if err := writePadded(bw, buildPathTable(jolDirs, true, true)); err != nil {
		return nil, err
	}

	// 6. PVD Directory Extents
	for _, d := range pvdDirs {
		dirBytes := buildDirBytes(d, false)
		if _, err := bw.Write(dirBytes); err != nil {
			return nil, fmt.Errorf("خطأ أثناء كتابة مجلدات PVD: %w", err)
		}
	}

	// 7. Joliet Directory Extents
	for _, d := range jolDirs {
		dirBytes := buildDirBytes(d, true)
		if _, err := bw.Write(dirBytes); err != nil {
			return nil, fmt.Errorf("خطأ أثناء كتابة مجلدات Joliet: %w", err)
		}
	}

	// 8. File Data Extents (streamed directly from disk)
	var bytesWritten int64
	copyBuf := make([]byte, 512*1024)
	for i, f := range files {
		if isCanceled(opts.Cancel) {
			return nil, ErrCanceled
		}
		if opts.OnProgress != nil {
			opts.OnProgress(ProgressInfo{
				Phase:          "write",
				FilesProcessed: i,
				TotalFiles:     len(files),
				BytesWritten:   bytesWritten,
				TotalBytes:     totalBytes,
				CurrentItem:    f.origName,
			})
		}

		if f.size == 0 {
			continue
		}

		written, err := copyFileToISO(bw, f.srcPath, f.size, copyBuf, opts.Cancel, func(delta int64) {
			bytesWritten += delta
			if opts.OnProgress != nil {
				opts.OnProgress(ProgressInfo{
					Phase:          "write",
					FilesProcessed: i,
					TotalFiles:     len(files),
					BytesWritten:   bytesWritten,
					TotalBytes:     totalBytes,
					CurrentItem:    f.origName,
				})
			}
		})
		if err != nil {
			return nil, err
		}
		rem := written % sectorSize
		if rem != 0 {
			pad := sectorSize - rem
			if _, err := bw.Write(zeroSector[:pad]); err != nil {
				return nil, fmt.Errorf("خطأ أثناء محاذاة القطاعات: %w", err)
			}
		}
	}

	if err := bw.Flush(); err != nil {
		return nil, fmt.Errorf("خطأ أثناء تفريغ البيانات إلى القرص: %w", err)
	}
	if err := outFile.Sync(); err != nil {
		return nil, fmt.Errorf("خطأ أثناء مزامنة الملف: %w", err)
	}
	if err := outFile.Close(); err != nil {
		outFile = nil
		return nil, fmt.Errorf("خطأ أثناء إغلاق ملف الأيزو: %w", err)
	}
	outFile = nil

	// Replace existing target if present
	_ = os.Remove(toWinLongPath(outAbs))
	if err := os.Rename(toWinLongPath(tmpPath), toWinLongPath(outAbs)); err != nil {
		return nil, fmt.Errorf("تعذر حفظ ملف الأيزو النهائي: %w", err)
	}
	cleanupTmp = false

	if opts.OnProgress != nil {
		opts.OnProgress(ProgressInfo{
			Phase:          "write",
			FilesProcessed: len(files),
			TotalFiles:     len(files),
			BytesWritten:   totalBytes,
			TotalBytes:     totalBytes,
			CurrentItem:    filepath.Base(outAbs),
		})
	}

	return &BuildResult{
		OutputPath:   outAbs,
		TotalFiles:   len(files),
		TotalDirs:    len(jolDirs),
		TotalBytes:   totalBytes,
		ISOSizeBytes: int64(totalSectors) * sectorSize,
		VolumeLabel:  volLabel,
	}, nil
}

func scanDirectory(root *isoEntry, files *[]*isoEntry, allDirs *[]*isoEntry, totalBytes *int64, opts BuildOptions) error {
	queue := []*isoEntry{root}
	*allDirs = append(*allDirs, root)

	for len(queue) > 0 {
		if isCanceled(opts.Cancel) {
			return ErrCanceled
		}
		cur := queue[0]
		queue = queue[1:]

		entries, err := os.ReadDir(toWinLongPath(cur.srcPath))
		if err != nil {
			return fmt.Errorf("تعذر قراءة المجلد '%s': %w", cur.srcPath, err)
		}

		for _, de := range entries {
			if isCanceled(opts.Cancel) {
				return ErrCanceled
			}
			fullPath := filepath.Join(cur.srcPath, de.Name())

			// Skip symlinks/junctions to prevent directory loops
			if de.Type()&os.ModeSymlink != 0 {
				continue
			}

			if !opts.IncludeHidden && isHiddenOrSystemWin(fullPath) {
				continue
			}

			info, err := de.Info()
			if err != nil {
				return fmt.Errorf("تعذر قراءة معلومات '%s': %w", fullPath, err)
			}

			if de.IsDir() {
				if len(*allDirs) >= maxDirsCount {
					return fmt.Errorf("عدد المجلدات يتجاوز الحد الأقصى (%d)", maxDirsCount)
				}
				childDir := &isoEntry{
					isDir:    true,
					srcPath:  fullPath,
					origName: de.Name(),
					modTime:  info.ModTime(),
					parent:   cur,
				}
				cur.children = append(cur.children, childDir)
				*allDirs = append(*allDirs, childDir)
				queue = append(queue, childDir)
			} else if info.Mode().IsRegular() {
				childFile := &isoEntry{
					isDir:    false,
					srcPath:  fullPath,
					origName: de.Name(),
					size:     info.Size(),
					modTime:  info.ModTime(),
					parent:   cur,
				}
				cur.children = append(cur.children, childFile)
				*files = append(*files, childFile)
				*totalBytes += info.Size()

				if opts.OnProgress != nil && len(*files)%50 == 0 {
					opts.OnProgress(ProgressInfo{
						Phase:       "scan",
						TotalFiles:  len(*files),
						TotalBytes:  *totalBytes,
						CurrentItem: de.Name(),
					})
				}
			}
		}
	}
	return nil
}

func assignNames(dir *isoEntry) {
	usedPVD := make(map[string]struct{}, len(dir.children))
	usedJol := make(map[string]struct{}, len(dir.children))

	for _, c := range dir.children {
		// 1. Joliet UTF-16BE name (max 110 UTF-16 code units, unique case-insensitively within parent)
		jName := makeUniqueJolietName(c.origName, maxJolietU16, usedJol)
		u16 := utf16.Encode([]rune(jName))
		c.jolietU16 = u16
		c.jolietBytes = encodeUTF16BE(u16)

		// 2. PVD ASCII fallback name (ISO 9660 d-characters)
		pName, pBase, pExt := makeUniquePVDName(c.origName, c.isDir, usedPVD)
		c.pvdName = pName
		c.pvdBase = pBase
		c.pvdExt = pExt
	}
}

func makeUniqueJolietName(name string, maxLen int, used map[string]struct{}) string {
	u16 := utf16.Encode([]rune(name))
	if len(u16) > maxLen {
		name = truncateJolietPreservingExt(name, maxLen, "")
	}
	key := strings.ToLower(name)
	if _, exists := used[key]; !exists {
		used[key] = struct{}{}
		return name
	}
	for n := 1; ; n++ {
		suffix := fmt.Sprintf("~%d", n)
		cand := truncateJolietPreservingExt(name, maxLen, suffix)
		cKey := strings.ToLower(cand)
		if _, exists := used[cKey]; !exists {
			used[cKey] = struct{}{}
			return cand
		}
	}
}

func truncateJolietPreservingExt(name string, maxU16 int, suffix string) string {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	if len(utf16.Encode([]rune(ext))) > maxU16/2 {
		ext = ""
		base = name
	}
	sufU16 := utf16.Encode([]rune(suffix))
	extU16 := utf16.Encode([]rune(ext))
	avail := maxU16 - len(sufU16) - len(extU16)
	if avail < 1 {
		avail = 1
		extU16 = nil
	}
	baseU16 := utf16.Encode([]rune(base))
	if len(baseU16) > avail {
		baseU16 = safeSliceU16(baseU16, avail)
	}
	res := make([]uint16, 0, len(baseU16)+len(sufU16)+len(extU16))
	res = append(res, baseU16...)
	res = append(res, sufU16...)
	res = append(res, extU16...)
	return string(utf16.Decode(res))
}

func safeSliceU16(u []uint16, limit int) []uint16 {
	if limit >= len(u) {
		return u
	}
	if limit <= 0 {
		return nil
	}
	// Do not leave an orphaned high surrogate (0xD800..0xDBFF) at the end
	last := u[limit-1]
	if last >= 0xD800 && last <= 0xDBFF {
		limit--
	}
	return u[:limit]
}

func makeUniquePVDName(orig string, isDir bool, used map[string]struct{}) (full, base, ext string) {
	sanitize := func(s string) string {
		var b strings.Builder
		for _, r := range s {
			switch {
			case r >= 'a' && r <= 'z':
				b.WriteRune(r - 'a' + 'A')
			case (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_':
				b.WriteRune(r)
			case r == ' ' || r == '-' || r == '.':
				b.WriteByte('_')
			}
		}
		return strings.Trim(b.String(), "_")
	}

	if isDir {
		rawBase := sanitize(orig)
		if rawBase == "" {
			rawBase = "DIR"
		}
		if len(rawBase) > 24 {
			rawBase = rawBase[:24]
		}
		cand := rawBase
		for n := 1; ; n++ {
			if _, ok := used[cand]; !ok {
				used[cand] = struct{}{}
				return cand, cand, ""
			}
			suf := fmt.Sprintf("_%d", n)
			trimLen := 24 - len(suf)
			if trimLen < 1 {
				trimLen = 1
			}
			b := rawBase
			if len(b) > trimLen {
				b = b[:trimLen]
			}
			cand = b + suf
		}
	}

	rawExt := filepath.Ext(orig)
	rawName := strings.TrimSuffix(orig, rawExt)
	sBase := sanitize(rawName)
	if sBase == "" {
		sBase = "FILE"
	}
	if len(sBase) > 18 {
		sBase = sBase[:18]
	}
	sExt := sanitize(strings.TrimPrefix(rawExt, "."))
	if len(sExt) > 8 {
		sExt = sExt[:8]
	}

	formatFile := func(b, e string) string {
		if e == "" {
			return b + ";1"
		}
		return b + "." + e + ";1"
	}

	cand := formatFile(sBase, sExt)
	for n := 1; ; n++ {
		if _, ok := used[cand]; !ok {
			used[cand] = struct{}{}
			curBase := strings.TrimSuffix(strings.TrimSuffix(cand, ";1"), "."+sExt)
			return cand, curBase, sExt
		}
		suf := fmt.Sprintf("_%d", n)
		trimLen := 18 - len(suf)
		if trimLen < 1 {
			trimLen = 1
		}
		b := sBase
		if len(b) > trimLen {
			b = b[:trimLen]
		}
		cand = formatFile(b+suf, sExt)
	}
}

func sortedChildren(d *isoEntry, joliet bool) []*isoEntry {
	out := make([]*isoEntry, len(d.children))
	copy(out, d.children)
	if joliet {
		sort.Slice(out, func(i, j int) bool {
			return compareJolietU16(out[i].jolietU16, out[j].jolietU16) < 0
		})
	} else {
		sort.Slice(out, func(i, j int) bool {
			return comparePVDNames(out[i], out[j]) < 0
		})
	}
	return out
}

// compareJolietU16 compares two UTF-16 code unit slices padded with 0x0020 (space) per ECMA-119 / Joliet.
func compareJolietU16(a, b []uint16) int {
	maxLen := len(a)
	if len(b) > maxLen {
		maxLen = len(b)
	}
	for i := 0; i < maxLen; i++ {
		ca := uint16(0x0020)
		if i < len(a) {
			ca = a[i]
		}
		cb := uint16(0x0020)
		if i < len(b) {
			cb = b[i]
		}
		if ca < cb {
			return -1
		}
		if ca > cb {
			return 1
		}
	}
	return 0
}

// comparePVDNames follows ISO 9660 §9.3: compare base padded with spaces, then ext padded with spaces.
func comparePVDNames(a, b *isoEntry) int {
	cmpPadded := func(s1, s2 string) int {
		n := len(s1)
		if len(s2) > n {
			n = len(s2)
		}
		for i := 0; i < n; i++ {
			c1 := byte(' ')
			if i < len(s1) {
				c1 = s1[i]
			}
			c2 := byte(' ')
			if i < len(s2) {
				c2 = s2[i]
			}
			if c1 < c2 {
				return -1
			}
			if c1 > c2 {
				return 1
			}
		}
		return 0
	}
	if c := cmpPadded(a.pvdBase, b.pvdBase); c != 0 {
		return c
	}
	if c := cmpPadded(a.pvdExt, b.pvdExt); c != 0 {
		return c
	}
	if a.isDir != b.isDir {
		if a.isDir {
			return -1
		}
		return 1
	}
	return 0
}

func buildBFSOrder(root *isoEntry, joliet bool) []*isoEntry {
	var list []*isoEntry
	queue := []*isoEntry{root}
	for len(queue) > 0 {
		d := queue[0]
		queue = queue[1:]
		list = append(list, d)
		for _, c := range sortedChildren(d, joliet) {
			if c.isDir {
				queue = append(queue, c)
			}
		}
	}
	return list
}

func dirRecordLen(idLen int) int {
	recLen := 33 + idLen
	if recLen%2 != 0 {
		recLen++
	}
	return recLen
}

func measureDirSize(d *isoEntry, joliet bool) uint32 {
	offset := 0
	addRec := func(idLen int) {
		rLen := dirRecordLen(idLen)
		if (offset%sectorSize)+rLen > sectorSize {
			offset += sectorSize - (offset % sectorSize)
		}
		offset += rLen
	}

	// "." and ".."
	addRec(1)
	addRec(1)

	for _, c := range sortedChildren(d, joliet) {
		idLen := len(c.pvdName)
		if joliet {
			idLen = len(c.jolietBytes)
		}
		if c.isDir || c.size == 0 {
			addRec(idLen)
			continue
		}
		rem := uint64(c.size)
		for rem > 0 {
			addRec(idLen)
			if rem > maxExtentSize {
				rem -= maxExtentSize
			} else {
				rem = 0
			}
		}
	}

	if offset%sectorSize != 0 {
		offset += sectorSize - (offset % sectorSize)
	}
	if offset == 0 {
		offset = sectorSize
	}
	return uint32(offset)
}

func buildDirBytes(d *isoEntry, joliet bool) []byte {
	totalSize := int(d.pvdDirSize)
	if joliet {
		totalSize = int(d.jolDirSize)
	}
	buf := make([]byte, totalSize)
	offset := 0

	appendRecord := func(lba uint32, size uint32, flags byte, modTime time.Time, id []byte) {
		rLen := dirRecordLen(len(id))
		if (offset%sectorSize)+rLen > sectorSize {
			offset += sectorSize - (offset % sectorSize)
		}
		rec := buf[offset : offset+rLen]
		rec[0] = byte(rLen)
		rec[1] = 0 // Extended attribute record length
		putBoth32(rec[2:10], lba)
		putBoth32(rec[10:18], size)
		putDirTimestamp(rec[18:25], modTime)
		rec[25] = flags
		rec[26] = 0 // File unit size
		rec[27] = 0 // Interleave gap size
		putBoth16(rec[28:32], 1)
		rec[32] = byte(len(id))
		copy(rec[33:33+len(id)], id)
		offset += rLen
	}

	selfLBA, selfSize := d.pvdDirLBA, d.pvdDirSize
	parentLBA, parentSize := d.parent.pvdDirLBA, d.parent.pvdDirSize
	if joliet {
		selfLBA, selfSize = d.jolDirLBA, d.jolDirSize
		parentLBA, parentSize = d.parent.jolDirLBA, d.parent.jolDirSize
	}

	// "." and ".."
	appendRecord(selfLBA, selfSize, 0x02, d.modTime, []byte{0x00})
	appendRecord(parentLBA, parentSize, 0x02, d.parent.modTime, []byte{0x01})

	for _, c := range sortedChildren(d, joliet) {
		var id []byte
		if joliet {
			id = c.jolietBytes
		} else {
			id = []byte(c.pvdName)
		}

		if c.isDir {
			cLBA, cSize := c.pvdDirLBA, c.pvdDirSize
			if joliet {
				cLBA, cSize = c.jolDirLBA, c.jolDirSize
			}
			appendRecord(cLBA, cSize, 0x02, c.modTime, id)
			continue
		}

		if c.size == 0 {
			appendRecord(0, 0, 0x00, c.modTime, id)
			continue
		}

		rem := uint64(c.size)
		curExtentLBA := c.dataLBA
		for rem > 0 {
			chunk := rem
			flags := byte(0x00)
			if chunk > maxExtentSize {
				chunk = maxExtentSize
				flags = 0x80 // Multi-extent (ISO 9660 Level 3)
			}
			appendRecord(curExtentLBA, uint32(chunk), flags, c.modTime, id)
			curExtentLBA += uint32(chunk / sectorSize)
			rem -= chunk
		}
	}

	return buf
}

func buildPathTable(dirs []*isoEntry, joliet bool, bigEndian bool) []byte {
	var buf bytes.Buffer
	for i, d := range dirs {
		var id []byte
		if i == 0 {
			id = []byte{0x00}
		} else if joliet {
			id = d.jolietBytes
		} else {
			id = []byte(d.pvdName)
		}

		lba := d.pvdDirLBA
		parentIdx := d.parent.pvdDirIndex
		if joliet {
			lba = d.jolDirLBA
			parentIdx = d.parent.jolDirIndex
		}
		if parentIdx == 0 {
			parentIdx = 1
		}

		buf.WriteByte(byte(len(id)))
		buf.WriteByte(0) // Extended attribute length
		var lbaBytes [4]byte
		var parBytes [2]byte
		if bigEndian {
			binary.BigEndian.PutUint32(lbaBytes[:], lba)
			binary.BigEndian.PutUint16(parBytes[:], parentIdx)
		} else {
			binary.LittleEndian.PutUint32(lbaBytes[:], lba)
			binary.LittleEndian.PutUint16(parBytes[:], parentIdx)
		}
		buf.Write(lbaBytes[:])
		buf.Write(parBytes[:])
		buf.Write(id)
		if len(id)%2 != 0 {
			buf.WriteByte(0)
		}
	}
	return buf.Bytes()
}

type volumeDescParams struct {
	isJoliet      bool
	volLabel      string
	totalSectors  uint32
	pathTableSize uint32
	pathTableLLBA uint32
	pathTableMLBA uint32
	root          *isoEntry
	now           time.Time
}

func buildVolumeDescriptor(p volumeDescParams) []byte {
	sec := make([]byte, sectorSize)
	if p.isJoliet {
		sec[0] = 2 // SVD
	} else {
		sec[0] = 1 // PVD
	}
	copy(sec[1:6], "CD001")
	sec[6] = 1 // Version
	sec[7] = 0 // Unused / Volume Flags

	if p.isJoliet {
		putJolietStr(sec[8:40], "WINDOWS")
		putJolietStr(sec[40:72], p.volLabel)
		// Escape sequences for UCS-2 Level 3: %/E
		sec[88] = 0x25
		sec[89] = 0x2F
		sec[90] = 0x45
		putJolietStr(sec[190:318], "")
		putJolietStr(sec[318:446], "")
		putJolietStr(sec[446:574], "FOLDERTOISO")
		putJolietStr(sec[574:702], "FOLDERTOISO")
		putJolietStr(sec[702:739], "")
		putJolietStr(sec[739:776], "")
		putJolietStr(sec[776:813], "")
	} else {
		putASCIIStr(sec[8:40], "WINDOWS")
		putASCIIStr(sec[40:72], sanitizePVDVolumeLabel(p.volLabel))
		putASCIIStr(sec[190:318], "")
		putASCIIStr(sec[318:446], "")
		putASCIIStr(sec[446:574], "FOLDERTOISO")
		putASCIIStr(sec[574:702], "FOLDERTOISO")
		putASCIIStr(sec[702:739], "")
		putASCIIStr(sec[739:776], "")
		putASCIIStr(sec[776:813], "")
	}

	putBoth32(sec[80:88], p.totalSectors)
	putBoth16(sec[120:124], 1)          // Volume Set Size
	putBoth16(sec[124:128], 1)          // Volume Sequence Number
	putBoth16(sec[128:132], sectorSize) // Logical Block Size
	putBoth32(sec[132:140], p.pathTableSize)
	binary.LittleEndian.PutUint32(sec[140:144], p.pathTableLLBA)
	binary.BigEndian.PutUint32(sec[148:152], p.pathTableMLBA)

	// Root directory record (34 bytes at offset 156..189)
	rootRec := sec[156:190]
	rootRec[0] = 34
	rootRec[1] = 0
	rootLBA, rootSize := p.root.pvdDirLBA, p.root.pvdDirSize
	if p.isJoliet {
		rootLBA, rootSize = p.root.jolDirLBA, p.root.jolDirSize
	}
	putBoth32(rootRec[2:10], rootLBA)
	putBoth32(rootRec[10:18], rootSize)
	putDirTimestamp(rootRec[18:25], p.root.modTime)
	rootRec[25] = 0x02 // Directory
	putBoth16(rootRec[28:32], 1)
	rootRec[32] = 1
	rootRec[33] = 0x00

	putVolTimestamp(sec[813:830], p.now)
	putVolTimestamp(sec[830:847], p.now)
	putZeroVolTimestamp(sec[847:864])
	putVolTimestamp(sec[864:881], p.now)
	sec[881] = 1 // File Structure Version
	return sec
}

func sanitizePVDVolumeLabel(label string) string {
	var b strings.Builder
	for _, r := range label {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r - 'a' + 'A')
		case (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == ' ':
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "ISO_ARCHIVE"
	}
	if len(out) > 32 {
		out = out[:32]
	}
	return out
}

func putASCIIStr(dst []byte, s string) {
	for i := range dst {
		dst[i] = ' '
	}
	copy(dst, s)
}

func putJolietStr(dst []byte, s string) {
	// Pad with UTF-16BE spaces (0x00 0x20), leave trailing odd byte 0 if len(dst) is odd (e.g. 37-byte fields)
	for i := 0; i+1 < len(dst); i += 2 {
		dst[i] = 0x00
		dst[i+1] = 0x20
	}
	if len(dst)%2 != 0 {
		dst[len(dst)-1] = 0x00
	}
	maxU16 := len(dst) / 2
	u16 := utf16.Encode([]rune(s))
	if len(u16) > maxU16 {
		u16 = safeSliceU16(u16, maxU16)
	}
	for i, v := range u16 {
		dst[i*2] = byte(v >> 8)
		dst[i*2+1] = byte(v)
	}
}

func encodeUTF16BE(u16 []uint16) []byte {
	out := make([]byte, len(u16)*2)
	for i, v := range u16 {
		out[i*2] = byte(v >> 8)
		out[i*2+1] = byte(v)
	}
	return out
}

func putBoth16(dst []byte, v uint16) {
	binary.LittleEndian.PutUint16(dst[0:2], v)
	binary.BigEndian.PutUint16(dst[2:4], v)
}

func putBoth32(dst []byte, v uint32) {
	binary.LittleEndian.PutUint32(dst[0:4], v)
	binary.BigEndian.PutUint32(dst[4:8], v)
}

func putDirTimestamp(dst []byte, t time.Time) {
	if t.IsZero() {
		t = time.Now()
	}
	yr := t.Year() - 1900
	if yr < 0 {
		yr = 0
	} else if yr > 255 {
		yr = 255
	}
	_, offSec := t.Zone()
	dst[0] = byte(yr)
	dst[1] = byte(t.Month())
	dst[2] = byte(t.Day())
	dst[3] = byte(t.Hour())
	dst[4] = byte(t.Minute())
	dst[5] = byte(t.Second())
	dst[6] = byte(int8(offSec / 900))
}

func putVolTimestamp(dst []byte, t time.Time) {
	_, offSec := t.Zone()
	cs := fmt.Sprintf("%04d%02d%02d%02d%02d%02d%02d",
		t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond()/10000000)
	copy(dst[:16], cs)
	dst[16] = byte(int8(offSec / 900))
}

func putZeroVolTimestamp(dst []byte) {
	copy(dst[:16], "0000000000000000")
	dst[16] = 0
}

func sectorsForBytes(n uint64) uint32 {
	if n == 0 {
		return 0
	}
	return uint32((n + sectorSize - 1) / sectorSize)
}

func writePadded(w io.Writer, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	rem := len(data) % sectorSize
	if rem != 0 {
		var zero [sectorSize]byte
		if _, err := w.Write(zero[:sectorSize-rem]); err != nil {
			return err
		}
	}
	return nil
}

func copyFileToISO(dst io.Writer, srcPath string, expectedSize int64, buf []byte, cancel <-chan struct{}, onChunk func(int64)) (int64, error) {
	f, err := os.Open(toWinLongPath(srcPath))
	if err != nil {
		return 0, fmt.Errorf("تعذر فتح الملف '%s': %w", srcPath, err)
	}
	defer f.Close()

	var total int64
	for total < expectedSize {
		if isCanceled(cancel) {
			return total, ErrCanceled
		}
		toRead := int64(len(buf))
		if expectedSize-total < toRead {
			toRead = expectedSize - total
		}
		n, rErr := f.Read(buf[:toRead])
		if n > 0 {
			if _, wErr := dst.Write(buf[:n]); wErr != nil {
				return total, fmt.Errorf("خطأ أثناء كتابة '%s': %w", srcPath, wErr)
			}
			total += int64(n)
			if onChunk != nil {
				onChunk(int64(n))
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return total, fmt.Errorf("خطأ أثناء قراءة '%s': %w", srcPath, rErr)
		}
	}
	// If file shrank during packaging, zero-pad up to expectedSize so ISO metadata remains exact
	if total < expectedSize {
		var zero [sectorSize]byte
		rem := expectedSize - total
		for rem > 0 {
			chunk := rem
			if chunk > int64(len(zero)) {
				chunk = int64(len(zero))
			}
			if _, wErr := dst.Write(zero[:chunk]); wErr != nil {
				return total, wErr
			}
			total += chunk
			rem -= chunk
		}
	}
	return total, nil
}

func isCanceled(ch <-chan struct{}) bool {
	if ch == nil {
		return false
	}
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func isSubPath(child, parent string) bool {
	c := strings.ToLower(filepath.Clean(child))
	p := strings.ToLower(filepath.Clean(parent))
	if c == p {
		return true
	}
	if !strings.HasSuffix(p, string(filepath.Separator)) {
		p += string(filepath.Separator)
	}
	return strings.HasPrefix(c, p)
}

func toWinLongPath(p string) string {
	if p == "" || strings.HasPrefix(p, `\\?\`) {
		return p
	}
	if len(p) < 240 {
		return p
	}
	if strings.HasPrefix(p, `\\`) {
		return `\\?\UNC\` + strings.TrimPrefix(p, `\\`)
	}
	return `\\?\` + p
}
