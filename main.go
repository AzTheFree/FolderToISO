package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	var cliMode, noHidden, helpFlag bool
	var labelVal string
	var pos []string

	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-cli" || a == "--cli":
			cliMode = true
		case a == "-no-hidden" || a == "--no-hidden":
			noHidden = true
		case a == "-h" || a == "-help" || a == "--help":
			helpFlag = true
		case a == "-label" || a == "--label":
			if i+1 < len(args) {
				i++
				labelVal = args[i]
			}
		case strings.HasPrefix(a, "-label="):
			labelVal = strings.TrimPrefix(a, "-label=")
		case strings.HasPrefix(a, "--label="):
			labelVal = strings.TrimPrefix(a, "--label=")
		default:
			pos = append(pos, a)
		}
	}

	if helpFlag {
		attachParentConsoleIfPresent()
		fmt.Println("FolderToISO - أداة ضغط المجلدات إلى ملفات ISO (ISO 9660 + Joliet UTF-16BE)")
		fmt.Println("الاستخدام:")
		fmt.Println("  FolderToISO.exe                      (فتح الواجهة الرسومية)")
		fmt.Println("  FolderToISO.exe <مجلد>               (فتح الواجهة وتحديد المجلد تلقائياً)")
		fmt.Println("  FolderToISO.exe -cli <مجلد> [ملف.iso] [-label اسم] [-no-hidden]")
		os.Exit(0)
	}

	if cliMode {
		attachParentConsoleIfPresent()
		if len(pos) < 1 {
			fmt.Fprintln(os.Stderr, "خطأ: يرجى تحديد مسار المجلد المصدر.")
			os.Exit(1)
		}
		src := filepath.Clean(pos[0])
		dst := ""
		if len(pos) >= 2 {
			dst = pos[1]
		} else {
			base := filepath.Base(src)
			if base == "" || base == "." || base == `\` {
				base = "archive"
			}
			dst = filepath.Join(filepath.Dir(src), base+".iso")
		}
		res, err := BuildISO(BuildOptions{
			SourceDir:     src,
			OutputPath:    dst,
			VolumeLabel:   strings.TrimSpace(labelVal),
			IncludeHidden: !noHidden,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "خطأ: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("تم إنشاء الأيزو بنجاح: %s (%d ملف، %d مجلد، الحجم: %s)\n",
			res.OutputPath, res.TotalFiles, res.TotalDirs, formatSize(res.ISOSizeBytes))
		os.Exit(0)
	}

	var initialSrc, initialDst string
	if len(pos) >= 1 {
		initialSrc = pos[0]
	}
	if len(pos) >= 2 {
		initialDst = pos[1]
	}
	os.Exit(runGUI(initialSrc, initialDst))
}
