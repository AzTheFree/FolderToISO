//go:build ignore

package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"math"
	"os"
)

const manifestXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0" xmlns:asmv3="urn:schemas-microsoft-com:asm.v3">
  <assemblyIdentity version="1.0.0.0" processorArchitecture="*" name="FolderToISO" type="win32"/>
  <description>Folder to ISO Packager</description>
  <dependency>
    <dependentAssembly>
      <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
    </dependentAssembly>
  </dependency>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{35138b9a-5d96-4fbd-8e2d-a2440225f93a}"/>
      <supportedOS Id="{4a2f28e3-53b9-4441-ba9c-d69d4a4a6e38}"/>
      <supportedOS Id="{1f676c76-80e1-4239-95bb-83d0f6d0da78}"/>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
    </application>
  </compatibility>
  <asmv3:application>
    <asmv3:windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true</dpiAware>
      <longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware>
    </asmv3:windowsSettings>
  </asmv3:application>
</assembly>
`

// makeDiscIconPNG generates a crisp optical disc icon with a folder accent (valid on Win7+ via PNG-in-ICO or BMP-in-ICO).
// Note: Windows 7+ supports PNG-compressed icons in ICO/RT_ICON for >= 32x32, and BMP DIB for 16x16/32x32/48x48.
// Using raw 32-bit BGRA BMP DIB works universally across XP, Win7, Win8, Win10, Win11!
func makeDiscIconDIB(size int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	cx := float64(size-1) / 2.0
	cy := float64(size-1) / 2.0
	outerR := float64(size) * 0.45
	innerR := float64(size) * 0.14
	ringR := float64(size) * 0.22

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx := float64(x) - cx
			dy := float64(y) - cy
			dist := math.Hypot(dx, dy)
			if dist > outerR+0.8 || dist < innerR-0.6 {
				continue
			}

			// Anti-aliased alpha
			alpha := 1.0
			if dist > outerR-0.7 {
				alpha = clamp01((outerR + 0.8 - dist) / 1.5)
			} else if dist < innerR+0.6 {
				alpha = clamp01((dist - (innerR - 0.6)) / 1.2)
			}

			// Metallic blue-silver disc gradient + iridescent sheen
			angle := math.Atan2(dy, dx)
			sheen := 0.5 + 0.5*math.Sin(angle*2.0+0.9)
			r := 185.0 + sheen*45.0
			g := 208.0 + sheen*35.0
			b := 238.0 + sheen*17.0

			if dist < ringR {
				r, g, b = 130, 160, 200
			} else if dist > outerR-float64(size)*0.06 {
				r, g, b = 60, 115, 195
			}

			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(clamp255(r)),
				G: uint8(clamp255(g)),
				B: uint8(clamp255(b)),
				A: uint8(clamp255(alpha * 255)),
			})
		}
	}

	// Small golden folder badge in bottom-right corner
	fx0 := int(float64(size) * 0.48)
	fy0 := int(float64(size) * 0.54)
	fx1 := int(float64(size) * 0.94)
	fy1 := int(float64(size) * 0.90)
	tabW := int(float64(fx1-fx0) * 0.42)
	tabH := maxInt(2, int(float64(fy1-fy0)*0.22))
	for y := fy0; y <= fy1; y++ {
		for x := fx0; x <= fx1; x++ {
			if y < fy0+tabH && x > fx0+tabW {
				continue
			}
			isBorder := x == fx0 || x == fx1 || y == fy1 || (y == fy0 && x <= fx0+tabW) || (y == fy0+tabH && x > fx0+tabW)
			if isBorder {
				img.SetNRGBA(x, y, color.NRGBA{R: 165, G: 110, B: 20, A: 255})
			} else if y < fy0+tabH+2 {
				img.SetNRGBA(x, y, color.NRGBA{R: 252, G: 210, B: 92, A: 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 245, G: 185, B: 55, A: 255})
			}
		}
	}

	// Build 32-bit BI_RGB DIB (bottom-up BGRA + 1bpp AND mask)
	var buf bytes.Buffer
	andStride := ((size + 31) / 32) * 4
	imgSize := size*size*4 + andStride*size
	// BITMAPINFOHEADER (40 bytes)
	binary.Write(&buf, binary.LittleEndian, uint32(40))
	binary.Write(&buf, binary.LittleEndian, int32(size))
	binary.Write(&buf, binary.LittleEndian, int32(size*2)) // height includes AND mask
	binary.Write(&buf, binary.LittleEndian, uint16(1))
	binary.Write(&buf, binary.LittleEndian, uint16(32))
	binary.Write(&buf, binary.LittleEndian, uint32(0)) // BI_RGB
	binary.Write(&buf, binary.LittleEndian, uint32(imgSize))
	binary.Write(&buf, binary.LittleEndian, int32(0))
	binary.Write(&buf, binary.LittleEndian, int32(0))
	binary.Write(&buf, binary.LittleEndian, uint32(0))
	binary.Write(&buf, binary.LittleEndian, uint32(0))

	// Bottom-up BGRA
	for y := size - 1; y >= 0; y-- {
		for x := 0; x < size; x++ {
			c := img.NRGBAAt(x, y)
			buf.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}
	// AND mask (bottom-up)
	andRow := make([]byte, andStride)
	for y := size - 1; y >= 0; y-- {
		for i := range andRow {
			andRow[i] = 0
		}
		for x := 0; x < size; x++ {
			if img.NRGBAAt(x, y).A == 0 {
				andRow[x/8] |= 1 << uint(7-(x%8))
			}
		}
		buf.Write(andRow)
	}
	return buf.Bytes()
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clamp255(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

type resItem struct {
	typeID uint16
	nameID uint16
	langID uint16
	data   []byte
}

func buildRSRC(items []resItem) ([]byte, []uint32) {
	// Group by typeID -> nameID -> langID (sorted ascending by ID)
	// For simplicity items are already ordered: RT_ICON(3), RT_GROUP_ICON(14), RT_MANIFEST(24)
	type nameGroup struct {
		nameID uint16
		langs  []resItem
	}
	type typeGroup struct {
		typeID uint16
		names  []nameGroup
	}
	var types []typeGroup
	for _, it := range items {
		ti := -1
		for i := range types {
			if types[i].typeID == it.typeID {
				ti = i
				break
			}
		}
		if ti == -1 {
			types = append(types, typeGroup{typeID: it.typeID})
			ti = len(types) - 1
		}
		ni := -1
		for i := range types[ti].names {
			if types[ti].names[i].nameID == it.nameID {
				ni = i
				break
			}
		}
		if ni == -1 {
			types[ti].names = append(types[ti].names, nameGroup{nameID: it.nameID})
			ni = len(types[ti].names) - 1
		}
		types[ti].names[ni].langs = append(types[ti].names[ni].langs, it)
	}

	// Calculate directory layout sizes:
	// Level 1 (Type): 16 + 8*len(types)
	// Level 2 (Name): sum over types of (16 + 8*len(names))
	// Level 3 (Lang): sum over names of (16 + 8*len(langs))
	// Data Entries: len(items) * 16
	l1Size := 16 + 8*len(types)
	l2Offset := l1Size
	l2Size := 0
	l3Count := 0
	for _, tg := range types {
		l2Size += 16 + 8*len(tg.names)
		l3Count += len(tg.names)
	}
	l3Offset := l2Offset + l2Size
	l3Size := 0
	for _, tg := range types {
		for _, ng := range tg.names {
			l3Size += 16 + 8*len(ng.langs)
		}
	}
	dataEntriesOffset := l3Offset + l3Size
	dataEntriesSize := len(items) * 16
	rawDataOffset := (dataEntriesOffset + dataEntriesSize + 7) &^ 7

	var buf bytes.Buffer
	writeDirHeader := func(numIDs int) {
		binary.Write(&buf, binary.LittleEndian, uint32(0)) // Characteristics
		binary.Write(&buf, binary.LittleEndian, uint32(0)) // TimeDateStamp
		binary.Write(&buf, binary.LittleEndian, uint16(0)) // MajorVersion
		binary.Write(&buf, binary.LittleEndian, uint16(0)) // MinorVersion
		binary.Write(&buf, binary.LittleEndian, uint16(0)) // NumberOfNamedEntries
		binary.Write(&buf, binary.LittleEndian, uint16(numIDs))
	}

	// Level 1
	writeDirHeader(len(types))
	curL2 := l2Offset
	for _, tg := range types {
		binary.Write(&buf, binary.LittleEndian, uint32(tg.typeID))
		binary.Write(&buf, binary.LittleEndian, uint32(curL2)|0x80000000)
		curL2 += 16 + 8*len(tg.names)
	}

	// Level 2
	curL3 := l3Offset
	for _, tg := range types {
		writeDirHeader(len(tg.names))
		for _, ng := range tg.names {
			binary.Write(&buf, binary.LittleEndian, uint32(ng.nameID))
			binary.Write(&buf, binary.LittleEndian, uint32(curL3)|0x80000000)
			curL3 += 16 + 8*len(ng.langs)
		}
	}

	// Level 3
	curDE := dataEntriesOffset
	for _, tg := range types {
		for _, ng := range tg.names {
			writeDirHeader(len(ng.langs))
			for _, it := range ng.langs {
				binary.Write(&buf, binary.LittleEndian, uint32(it.langID))
				binary.Write(&buf, binary.LittleEndian, uint32(curDE))
				curDE += 16
			}
		}
	}

	// Data Entries & Relocations
	var relocOffsets []uint32
	curRaw := rawDataOffset
	for _, tg := range types {
		for _, ng := range tg.names {
			for _, it := range ng.langs {
				relocOffsets = append(relocOffsets, uint32(buf.Len()))
				binary.Write(&buf, binary.LittleEndian, uint32(curRaw))
				binary.Write(&buf, binary.LittleEndian, uint32(len(it.data)))
				binary.Write(&buf, binary.LittleEndian, uint32(0))
				binary.Write(&buf, binary.LittleEndian, uint32(0))
				curRaw += (len(it.data) + 3) &^ 3
			}
		}
	}

	// Pad to rawDataOffset
	for buf.Len() < rawDataOffset {
		buf.WriteByte(0)
	}
	// Raw Data
	for _, tg := range types {
		for _, ng := range tg.names {
			for _, it := range ng.langs {
				buf.Write(it.data)
				for buf.Len()%4 != 0 {
					buf.WriteByte(0)
				}
			}
		}
	}
	return buf.Bytes(), relocOffsets
}

func writeCOFFSyso(path string, machine uint16, rsrc []byte, relocs []uint32) error {
	var out bytes.Buffer
	rawOffset := uint32(20 + 40) // COFF header + 1 section header
	relocOffset := rawOffset + uint32(len(rsrc))
	symtabOffset := relocOffset + uint32(len(relocs)*10)

	// IMAGE_FILE_HEADER (20 bytes)
	binary.Write(&out, binary.LittleEndian, machine)
	binary.Write(&out, binary.LittleEndian, uint16(1)) // NumberOfSections
	binary.Write(&out, binary.LittleEndian, uint32(0))
	binary.Write(&out, binary.LittleEndian, symtabOffset)
	binary.Write(&out, binary.LittleEndian, uint32(1)) // NumberOfSymbols
	binary.Write(&out, binary.LittleEndian, uint16(0)) // SizeOfOptionalHeader
	binary.Write(&out, binary.LittleEndian, uint16(0))

	// IMAGE_SECTION_HEADER (40 bytes)
	out.Write([]byte(".rsrc\x00\x00\x00"))
	binary.Write(&out, binary.LittleEndian, uint32(0))
	binary.Write(&out, binary.LittleEndian, uint32(0))
	binary.Write(&out, binary.LittleEndian, uint32(len(rsrc)))
	binary.Write(&out, binary.LittleEndian, rawOffset)
	binary.Write(&out, binary.LittleEndian, relocOffset)
	binary.Write(&out, binary.LittleEndian, uint32(0))
	binary.Write(&out, binary.LittleEndian, uint16(len(relocs)))
	binary.Write(&out, binary.LittleEndian, uint16(0))
	binary.Write(&out, binary.LittleEndian, uint32(0x40000040)) // INITIALIZED_DATA | MEM_READ

	// Section raw data
	out.Write(rsrc)

	// Relocations (IMAGE_REL_AMD64_ADDR32NB = 3, IMAGE_REL_I386_DIR32NB = 7)
	relType := uint16(3)
	if machine == 0x014c {
		relType = 7
	}
	for _, off := range relocs {
		binary.Write(&out, binary.LittleEndian, off)
		binary.Write(&out, binary.LittleEndian, uint32(0)) // symbol 0 (.rsrc)
		binary.Write(&out, binary.LittleEndian, relType)
	}

	// Symbol table: 1 symbol ".rsrc" (18 bytes) + string table size (4 bytes)
	out.Write([]byte(".rsrc\x00\x00\x00"))
	binary.Write(&out, binary.LittleEndian, uint32(0)) // Value
	binary.Write(&out, binary.LittleEndian, int16(1))  // SectionNumber (1-based)
	binary.Write(&out, binary.LittleEndian, uint16(0)) // Type
	out.WriteByte(3)                                   // IMAGE_SYM_CLASS_STATIC
	out.WriteByte(0)                                   // NumberOfAuxSymbols
	binary.Write(&out, binary.LittleEndian, uint32(4)) // Empty string table

	return os.WriteFile(path, out.Bytes(), 0644)
}

func main() {
	icon16 := makeDiscIconDIB(16)
	icon32 := makeDiscIconDIB(32)
	icon48 := makeDiscIconDIB(48)

	// GRPICONDIR (6 bytes + 3 * 14 bytes)
	var grp bytes.Buffer
	binary.Write(&grp, binary.LittleEndian, uint16(0)) // Reserved
	binary.Write(&grp, binary.LittleEndian, uint16(1)) // Type = 1 (Icon)
	binary.Write(&grp, binary.LittleEndian, uint16(3)) // Count = 3

	writeGrpEntry := func(sz int, dataLen int, id uint16) {
		grp.WriteByte(byte(sz)) // Width
		grp.WriteByte(byte(sz)) // Height
		grp.WriteByte(0)        // ColorCount
		grp.WriteByte(0)        // Reserved
		binary.Write(&grp, binary.LittleEndian, uint16(1))
		binary.Write(&grp, binary.LittleEndian, uint16(32))
		binary.Write(&grp, binary.LittleEndian, uint32(dataLen))
		binary.Write(&grp, binary.LittleEndian, id)
	}
	writeGrpEntry(16, len(icon16), 1)
	writeGrpEntry(32, len(icon32), 2)
	writeGrpEntry(48, len(icon48), 3)

	items := []resItem{
		{typeID: 3, nameID: 1, langID: 1033, data: icon16},
		{typeID: 3, nameID: 2, langID: 1033, data: icon32},
		{typeID: 3, nameID: 3, langID: 1033, data: icon48},
		{typeID: 14, nameID: 1, langID: 1033, data: grp.Bytes()},
		{typeID: 24, nameID: 1, langID: 1033, data: []byte(manifestXML)},
	}

	rsrc, relocs := buildRSRC(items)
	if err := writeCOFFSyso("rsrc_windows_amd64.syso", 0x8664, rsrc, relocs); err != nil {
		panic(err)
	}
	if err := writeCOFFSyso("rsrc_windows_386.syso", 0x014c, rsrc, relocs); err != nil {
		panic(err)
	}
}
