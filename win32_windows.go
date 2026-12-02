package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	comctl32 = syscall.NewLazyDLL("comctl32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")
	comdlg32 = syscall.NewLazyDLL("comdlg32.dll")

	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	procGetDeviceCaps       = gdi32.NewProc("GetDeviceCaps")
	procCreateFontW         = gdi32.NewProc("CreateFontW")
	procDeleteObject        = gdi32.NewProc("DeleteObject")
	procInitCommonControls  = comctl32.NewProc("InitCommonControlsEx")
	procSetProcessDPIAware  = user32.NewProc("SetProcessDPIAware")
	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procIsDialogMessageW    = user32.NewProc("IsDialogMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procSendMessageW        = user32.NewProc("SendMessageW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procUpdateWindow        = user32.NewProc("UpdateWindow")
	procEnableWindow        = user32.NewProc("EnableWindow")
	procSetWindowTextW      = user32.NewProc("SetWindowTextW")
	procGetWindowTextW      = user32.NewProc("GetWindowTextW")
	procGetWindowTextLenW   = user32.NewProc("GetWindowTextLengthW")
	procLoadCursorW         = user32.NewProc("LoadCursorW")
	procLoadIconW           = user32.NewProc("LoadIconW")
	procMessageBoxW         = user32.NewProc("MessageBoxW")
	procGetDC               = user32.NewProc("GetDC")
	procReleaseDC           = user32.NewProc("ReleaseDC")
	procGetSystemMetrics    = user32.NewProc("GetSystemMetrics")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procDragAcceptFiles     = shell32.NewProc("DragAcceptFiles")
	procDragQueryFileW      = shell32.NewProc("DragQueryFileW")
	procDragFinish          = shell32.NewProc("DragFinish")
	procSHBrowseForFolderW  = shell32.NewProc("SHBrowseForFolderW")
	procSHGetPathFromIDList = shell32.NewProc("SHGetPathFromIDListW")
	procShellExecuteW       = shell32.NewProc("ShellExecuteW")
	procCoInitializeEx      = ole32.NewProc("CoInitializeEx")
	procCoUninitialize      = ole32.NewProc("CoUninitialize")
	procCoCreateInstance    = ole32.NewProc("CoCreateInstance")
	procCoTaskMemFree       = ole32.NewProc("CoTaskMemFree")
	procGetSaveFileNameW    = comdlg32.NewProc("GetSaveFileNameW")
	procAttachConsole       = kernel32.NewProc("AttachConsole")
	procSetConsoleOutputCP  = kernel32.NewProc("SetConsoleOutputCP")
)

const (
	wsOverlapped  = 0x00000000
	wsCaption     = 0x00C00000
	wsSysMenu     = 0x00080000
	wsMinimizeBox = 0x00020000
	wsVisible     = 0x10000000
	wsChild       = 0x40000000
	wsTabStop     = 0x00010000
	wsBorder      = 0x00800000
	wsDisabled    = 0x08000000

	wsExClientEdge = 0x00000200
	wsExRight      = 0x00001000
	wsExRtlReading = 0x00002000
	wsExAcceptFile = 0x00000010

	esAutoHScroll = 0x0080
	esRight       = 0x0002

	bsPushButton    = 0x00000000
	bsDefPushButton = 0x00000001
	bsAutoCheckBox  = 0x00000003

	ssRight = 0x00000002

	pbsSmooth = 0x01

	wmDestroy    = 0x0002
	wmClose      = 0x0010
	wmSetFont    = 0x0030
	wmCommand    = 0x0111
	wmDropFiles  = 0x0233
	wmApp        = 0x8000
	wmAppProg    = wmApp + 1
	wmAppDone    = wmApp + 2
	bmGetCheck   = 0x00F0
	bmSetCheck   = 0x00F1
	bstChecked   = 1
	pbmSetRange  = 0x0406
	pbmSetPos    = 0x0402

	colorWindow   = 5
	colorBtnFace  = 15
	swShow        = 5
	idcArrow      = 32512
	logPixelsX    = 88
	smCxScreen    = 0
	smCyScreen    = 1
	mbOK          = 0x00000000
	mbYesNo       = 0x00000004
	mbIconError   = 0x00000010
	mbIconWarn    = 0x00000030
	mbIconInfo    = 0x00000040
	mbRtlReading  = 0x00100000
	mbRight       = 0x00080000
	idYes         = 6

	idcEditSrc    = 101
	idcBtnSrc     = 102
	idcEditDst    = 103
	idcBtnDst     = 104
	idcEditLabel  = 105
	idcChkHidden  = 106
	idcChkOpenDir = 107
	idcProgress   = 108
	idcStatus     = 109
	idcBtnStart   = 110
	idcBtnCancel  = 111
	idcBtnExplore = 112
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	clsidFileOpenDialog = guid{0xDC1C5A9C, 0xE88A, 0x4DDE, [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidIFileOpenDialog  = guid{0xD57C7288, 0xD4AD, 0x4768, [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
)

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type point struct {
	X int32
	Y int32
}

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type initCommonControlsEx struct {
	DwSize uint32
	DwICC  uint32
}

type browseInfoW struct {
	HwndOwner      uintptr
	PidlRoot       uintptr
	PszDisplayName *uint16
	LpszTitle      *uint16
	UlFlags        uint32
	Lpfn           uintptr
	LParam         uintptr
	IImage         int32
}

type openFileNameW struct {
	LStructSize       uint32
	HwndOwner         uintptr
	HInstance         uintptr
	LpstrFilter       *uint16
	LpstrCustomFilter *uint16
	NMaxCustFilter    uint32
	NFilterIndex      uint32
	LpstrFile         *uint16
	NMaxFile          uint32
	LpstrFileTitle    *uint16
	NMaxFileTitle     uint32
	LpstrInitialDir   *uint16
	LpstrTitle        *uint16
	Flags             uint32
	NFileOffset       uint16
	NFileExtension    uint16
	LpstrDefExt       *uint16
	LCustData         uintptr
	LpfnHook          uintptr
	LpTemplateName    *uint16
	PvReserved        uintptr
	DwReserved        uint32
	FlagsEx           uint32
}

type appUI struct {
	hInstance uintptr
	hwnd      uintptr
	hFont     uintptr
	hFontBold uintptr
	dpi       int32

	editSrc    uintptr
	btnSrc     uintptr
	editDst    uintptr
	btnDst     uintptr
	editLabel  uintptr
	chkHidden  uintptr
	chkOpenDir uintptr
	progress   uintptr
	lblStatus  uintptr
	btnStart   uintptr
	btnCancel  uintptr
	btnExplore uintptr

	mu          sync.Mutex
	running     bool
	cancelCh    chan struct{}
	lastProg    ProgressInfo
	lastResult  *BuildResult
	lastErr     error
	lastOutPath string
}

var globalUI *appUI

func isHiddenOrSystemWin(path string) bool {
	p, err := syscall.UTF16PtrFromString(toWinLongPath(path))
	if err != nil {
		return false
	}
	attrs, err := syscall.GetFileAttributes(p)
	if err != nil {
		return false
	}
	const fileAttrHidden = 0x2
	const fileAttrSystem = 0x4
	return (attrs & (fileAttrHidden | fileAttrSystem)) != 0
}

func attachParentConsoleIfPresent() bool {
	ret, _, _ := procAttachConsole.Call(^uintptr(0)) // ATTACH_PARENT_PROCESS = -1
	if ret == 0 {
		return false
	}
	_, _, _ = procSetConsoleOutputCP.Call(65001)
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout = f
		os.Stderr = f
	}
	return true
}

func runGUI(initialSrc, initialDst string) int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	_, _, _ = procSetProcessDPIAware.Call()
	_, _, _ = procCoInitializeEx.Call(0, 0x2) // COINIT_APARTMENTTHREADED
	defer procCoUninitialize.Call()

	icc := initCommonControlsEx{
		DwSize: uint32(unsafe.Sizeof(initCommonControlsEx{})),
		DwICC:  0x00000020 | 0x00004000, // ICC_PROGRESS_CLASS | ICC_STANDARD_CLASSES
	}
	_, _, _ = procInitCommonControls.Call(uintptr(unsafe.Pointer(&icc)))

	hInst, _, _ := procGetModuleHandleW.Call(0)
	ui := &appUI{
		hInstance: hInst,
		dpi:       getSystemDPI(),
	}
	globalUI = ui

	className := utf16Ptr("FolderToISOMainWin")
	cursor, _, _ := procLoadCursorW.Call(0, idcArrow)
	icon, _, _ := procLoadIconW.Call(hInst, 1)

	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		Style:         0x0003, // CS_HREDRAW | CS_VREDRAW
		LpfnWndProc:   syscall.NewCallback(wndProc),
		HInstance:     hInst,
		HIcon:         icon,
		HCursor:       cursor,
		HbrBackground: uintptr(colorBtnFace + 1),
		LpszClassName: className,
		HIconSm:       icon,
	}
	atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		showMsgBox(0, "تعذر تسجيل نافذة التطبيق", "خطأ", mbIconError)
		return 1
	}

	winW := ui.sc(600)
	winH := ui.sc(395)
	scrW, _, _ := procGetSystemMetrics.Call(smCxScreen)
	scrH, _, _ := procGetSystemMetrics.Call(smCyScreen)
	posX := (int32(scrW) - winW) / 2
	posY := (int32(scrH) - winH) / 2
	if posX < 0 {
		posX = 40
	}
	if posY < 0 {
		posY = 40
	}

	style := uintptr(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox)
	hwnd, _, _ := procCreateWindowExW.Call(
		wsExAcceptFile,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(utf16Ptr("ضاغط المجلدات إلى ISO — FolderToISO"))),
		style,
		uintptr(posX), uintptr(posY), uintptr(winW), uintptr(winH),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		showMsgBox(0, "تعذر إنشاء نافذة التطبيق", "خطأ", mbIconError)
		return 1
	}
	ui.hwnd = hwnd
	_, _, _ = procDragAcceptFiles.Call(hwnd, 1)

	if initialSrc != "" {
		ui.setSourceDir(initialSrc)
	}
	if initialDst != "" {
		setWinText(ui.editDst, initialDst)
	}

	_, _, _ = procShowWindow.Call(hwnd, swShow)
	_, _, _ = procUpdateWindow.Call(hwnd)

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		handled, _, _ := procIsDialogMessageW.Call(hwnd, uintptr(unsafe.Pointer(&m)))
		if handled == 0 {
			_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}

	if ui.hFont != 0 {
		_, _, _ = procDeleteObject.Call(ui.hFont)
	}
	if ui.hFontBold != 0 {
		_, _, _ = procDeleteObject.Call(ui.hFontBold)
	}
	return 0
}

func (ui *appUI) sc(px int32) int32 {
	return (px * ui.dpi) / 96
}

func (ui *appUI) initControls(hwnd uintptr) {
	ui.hwnd = hwnd
	ui.hFont = createUIFont(ui.sc(-14), false)
	ui.hFontBold = createUIFont(ui.sc(-14), true)

	addStatic := func(text string, x, y, w, h int32) uintptr {
		ctl := createCtl(0, "STATIC", text, wsChild|wsVisible|ssRight, ui.sc(x), ui.sc(y), ui.sc(w), ui.sc(h), hwnd, 0, ui.hInstance)
		sendFont(ctl, ui.hFont)
		return ctl
	}
	addEditRTL := func(id uintptr, x, y, w, h int32) uintptr {
		ctl := createCtl(wsExClientEdge|wsExRtlReading|wsExRight, "EDIT", "", wsChild|wsVisible|wsTabStop|esAutoHScroll|esRight, ui.sc(x), ui.sc(y), ui.sc(w), ui.sc(h), hwnd, id, ui.hInstance)
		sendFont(ctl, ui.hFont)
		return ctl
	}
	addEditLTR := func(id uintptr, x, y, w, h int32) uintptr {
		ctl := createCtl(wsExClientEdge, "EDIT", "", wsChild|wsVisible|wsTabStop|esAutoHScroll, ui.sc(x), ui.sc(y), ui.sc(w), ui.sc(h), hwnd, id, ui.hInstance)
		sendFont(ctl, ui.hFont)
		return ctl
	}
	addButton := func(id uintptr, text string, def bool, x, y, w, h int32) uintptr {
		st := uintptr(wsChild | wsVisible | wsTabStop | bsPushButton)
		if def {
			st |= bsDefPushButton
		}
		ctl := createCtl(0, "BUTTON", text, st, ui.sc(x), ui.sc(y), ui.sc(w), ui.sc(h), hwnd, id, ui.hInstance)
		if def {
			sendFont(ctl, ui.hFontBold)
		} else {
			sendFont(ctl, ui.hFont)
		}
		return ctl
	}
	addCheck := func(id uintptr, text string, checked bool, x, y, w, h int32) uintptr {
		ctl := createCtl(wsExRtlReading|wsExRight, "BUTTON", text, wsChild|wsVisible|wsTabStop|bsAutoCheckBox|bsRightButton(), ui.sc(x), ui.sc(y), ui.sc(w), ui.sc(h), hwnd, id, ui.hInstance)
		sendFont(ctl, ui.hFont)
		if checked {
			_, _, _ = procSendMessageW.Call(ctl, bmSetCheck, bstChecked, 0)
		}
		return ctl
	}

	// Client area ~ 584 x 356 at 96 DPI
	addStatic("المجلد المصدر (أو اسحب المجلد وأفلته داخل النافذة):", 16, 14, 552, 20)
	ui.btnSrc = addButton(idcBtnSrc, "اختيار مجلد...", false, 16, 38, 112, 26)
	ui.editSrc = addEditLTR(idcEditSrc, 136, 38, 432, 26)

	addStatic("مسار حفظ ملف الأيزو (.iso):", 16, 76, 552, 20)
	ui.btnDst = addButton(idcBtnDst, "حفظ باسم...", false, 16, 100, 112, 26)
	ui.editDst = addEditLTR(idcEditDst, 136, 100, 432, 26)

	addStatic("اسم القرص الظاهري عند الفتح (يدعم اللغة العربية):", 16, 138, 552, 20)
	ui.editLabel = addEditRTL(idcEditLabel, 16, 162, 552, 26)

	ui.chkHidden = addCheck(idcChkHidden, "تضمين الملفات والمجلدات المخفية (موصى به للتطبيقات)", true, 286, 200, 282, 22)
	ui.chkOpenDir = addCheck(idcChkOpenDir, "تحديد الملف في المستكشف بعد الانتهاء", true, 16, 200, 260, 22)

	ui.progress = createCtl(0, "msctls_progress32", "", wsChild|wsVisible|pbsSmooth, ui.sc(16), ui.sc(234), ui.sc(552), ui.sc(22), hwnd, idcProgress, ui.hInstance)
	_, _, _ = procSendMessageW.Call(ui.progress, pbmSetRange, 0, 1000)

	ui.lblStatus = addStatic("جاهز — اختر مجلداً أو اسحبه إلى النافذة ثم اضغط «إنشاء ملف ISO».", 16, 264, 552, 22)

	ui.btnStart = addButton(idcBtnStart, "إنشاء ملف ISO", true, 388, 300, 180, 36)
	ui.btnCancel = addButton(idcBtnCancel, "إلغاء", false, 272, 300, 106, 36)
	ui.btnExplore = addButton(idcBtnExplore, "فتح موقع الملف", false, 16, 300, 148, 36)

	_, _, _ = procEnableWindow.Call(ui.btnCancel, 0)
	_, _, _ = procEnableWindow.Call(ui.btnExplore, 0)
}

func bsRightButton() uintptr {
	const bsRightButtonFlag = 0x00000020
	return bsRightButtonFlag
}

func wndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	ui := globalUI
	switch uMsg {
	case 0x0001: // WM_CREATE
		if ui != nil {
			ui.initControls(hwnd)
		}
		return 0

	case wmDropFiles:
		if ui != nil {
			ui.handleDropFiles(wParam)
		}
		return 0

	case wmCommand:
		if ui != nil {
			id := uint16(wParam & 0xFFFF)
			switch id {
			case idcBtnSrc:
				ui.onPickSource()
			case idcBtnDst:
				ui.onPickDest()
			case idcBtnStart, 1: // IDOK
				ui.mu.Lock()
				busy := ui.running
				ui.mu.Unlock()
				if !busy {
					ui.onStart()
				}
			case idcBtnCancel, 2: // IDCANCEL
				ui.mu.Lock()
				busy := ui.running
				ui.mu.Unlock()
				if busy {
					ui.onCancel()
				}
			case idcBtnExplore:
				ui.onOpenOutputFolder()
			}
		}
		return 0

	case wmAppProg:
		if ui != nil {
			ui.onProgressTick()
		}
		return 0

	case wmAppDone:
		if ui != nil {
			ui.onBuildDone()
		}
		return 0

	case wmClose:
		if ui != nil {
			ui.mu.Lock()
			isRunning := ui.running
			ui.mu.Unlock()
			if isRunning {
				ans := showMsgBox(hwnd, "عملية إنشاء ملف الأيزو ما زالت جارية. هل تريد إلغاءها وإغلاق البرنامج؟", "تأكيد الإغلاق", mbYesNo|mbIconWarn)
				if ans != idYes {
					return 0
				}
				ui.onCancel()
			}
		}
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0

	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}

	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return ret
}

func (ui *appUI) handleDropFiles(hDrop uintptr) {
	defer procDragFinish.Call(hDrop)

	ui.mu.Lock()
	busy := ui.running
	ui.mu.Unlock()
	if busy {
		return
	}

	var buf [1024]uint16
	n, _, _ := procDragQueryFileW.Call(hDrop, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return
	}
	dropped := syscall.UTF16ToString(buf[:n])
	info, err := os.Stat(toWinLongPath(dropped))
	if err != nil || !info.IsDir() {
		showMsgBox(ui.hwnd, "يرجى إفلات مجلد صالح (وليس ملفاً منفرداً).", "تنبيه", mbIconWarn)
		return
	}
	ui.setSourceDir(dropped)
}

func (ui *appUI) setSourceDir(dir string) {
	dir = filepath.Clean(dir)
	setWinText(ui.editSrc, dir)
	base := filepath.Base(dir)
	if base == "" || base == "." || base == `\` {
		base = "Archive"
	}
	parent := filepath.Dir(dir)
	defaultOut := filepath.Join(parent, base+".iso")
	if strings.EqualFold(filepath.Clean(parent), dir) {
		defaultOut = filepath.Join(dir, base+".iso")
	}
	setWinText(ui.editDst, defaultOut)
	setWinText(ui.editLabel, base)
	setWinText(ui.lblStatus, "جاهز — اضغط «إنشاء ملف ISO» لبدء الضغط.")
	_, _, _ = procSendMessageW.Call(ui.progress, pbmSetPos, 0, 0)
}

func (ui *appUI) onPickSource() {
	folder, ok := pickFolderDialog(ui.hwnd, "اختر المجلد المراد تحويله إلى ملف ISO")
	if !ok || folder == "" {
		return
	}
	ui.setSourceDir(folder)
}

func (ui *appUI) onPickDest() {
	cur := getWinText(ui.editDst)
	if cur == "" {
		src := strings.TrimSpace(getWinText(ui.editSrc))
		if src != "" {
			cur = filepath.Join(filepath.Dir(src), filepath.Base(src)+".iso")
		} else {
			cur = "archive.iso"
		}
	}
	chosen, ok := saveISODialog(ui.hwnd, cur)
	if !ok || chosen == "" {
		return
	}
	setWinText(ui.editDst, chosen)
}

func (ui *appUI) setControlsBusy(busy bool) {
	en := uintptr(1)
	dis := uintptr(0)
	if busy {
		en, dis = 0, 1
	}
	for _, h := range []uintptr{ui.editSrc, ui.btnSrc, ui.editDst, ui.btnDst, ui.editLabel, ui.chkHidden, ui.chkOpenDir, ui.btnStart} {
		_, _, _ = procEnableWindow.Call(h, en)
	}
	_, _, _ = procEnableWindow.Call(ui.btnCancel, dis)
	if busy {
		_, _, _ = procEnableWindow.Call(ui.btnExplore, 0)
	}
}

func (ui *appUI) onStart() {
	src := strings.TrimSpace(getWinText(ui.editSrc))
	dst := strings.TrimSpace(getWinText(ui.editDst))
	lbl := strings.TrimSpace(getWinText(ui.editLabel))

	if src == "" {
		showMsgBox(ui.hwnd, "يرجى اختيار المجلد المصدر أولاً.", "تنبيه", mbIconWarn)
		return
	}
	if dst == "" {
		showMsgBox(ui.hwnd, "يرجى تحديد مسار حفظ ملف الأيزو.", "تنبيه", mbIconWarn)
		return
	}

	if _, err := os.Stat(toWinLongPath(dst)); err == nil {
		ans := showMsgBox(ui.hwnd, "الملف الناتج موجود بالفعل. هل تريد استبداله؟", "تأكيد الاستبدال", mbYesNo|mbIconWarn)
		if ans != idYes {
			return
		}
	}

	incHidden := isChecked(ui.chkHidden)
	cancelCh := make(chan struct{})

	ui.mu.Lock()
	if ui.running {
		ui.mu.Unlock()
		return
	}
	ui.running = true
	ui.cancelCh = cancelCh
	ui.lastResult = nil
	ui.lastErr = nil
	ui.lastProg = ProgressInfo{Phase: "scan"}
	ui.mu.Unlock()

	ui.setControlsBusy(true)
	_, _, _ = procSendMessageW.Call(ui.progress, pbmSetPos, 0, 0)
	setWinText(ui.lblStatus, "جاري فحص المجلد والملفات...")

	go func() {
		res, err := BuildISO(BuildOptions{
			SourceDir:     src,
			OutputPath:    dst,
			VolumeLabel:   lbl,
			IncludeHidden: incHidden,
			Cancel:        cancelCh,
			OnProgress: func(p ProgressInfo) {
				ui.mu.Lock()
				ui.lastProg = p
				ui.mu.Unlock()
				_, _, _ = procPostMessageW.Call(ui.hwnd, wmAppProg, 0, 0)
			},
		})
		ui.mu.Lock()
		ui.lastResult = res
		ui.lastErr = err
		if res != nil {
			ui.lastOutPath = res.OutputPath
		}
		ui.mu.Unlock()
		_, _, _ = procPostMessageW.Call(ui.hwnd, wmAppDone, 0, 0)
	}()
}

func (ui *appUI) onCancel() {
	ui.mu.Lock()
	ch := ui.cancelCh
	ui.cancelCh = nil
	ui.mu.Unlock()
	if ch != nil {
		close(ch)
		setWinText(ui.lblStatus, "جاري إلغاء العملية وتنظيف الملفات المؤقتة...")
		_, _, _ = procEnableWindow.Call(ui.btnCancel, 0)
	}
}

func (ui *appUI) onProgressTick() {
	ui.mu.Lock()
	p := ui.lastProg
	running := ui.running
	ui.mu.Unlock()
	if !running {
		return
	}

	if p.Phase == "scan" {
		setWinText(ui.lblStatus, fmt.Sprintf("جاري الفحص... (%d ملف | %s)", p.TotalFiles, formatSize(p.TotalBytes)))
		return
	}

	pct := int32(0)
	if p.TotalBytes > 0 {
		pct = int32((p.BytesWritten * 1000) / p.TotalBytes)
		if pct > 1000 {
			pct = 1000
		}
	} else if p.TotalFiles > 0 {
		pct = int32((p.FilesProcessed * 1000) / p.TotalFiles)
	}
	_, _, _ = procSendMessageW.Call(ui.progress, pbmSetPos, uintptr(pct), 0)

	item := p.CurrentItem
	if len([]rune(item)) > 36 {
		r := []rune(item)
		item = string(r[:33]) + "..."
	}
	setWinText(ui.lblStatus, fmt.Sprintf("جاري الضغط: %d%% (%d / %d ملف) — %s", pct/10, p.FilesProcessed, p.TotalFiles, item))
}

func (ui *appUI) onBuildDone() {
	ui.mu.Lock()
	ui.running = false
	ui.cancelCh = nil
	res := ui.lastResult
	err := ui.lastErr
	ui.mu.Unlock()

	ui.setControlsBusy(false)

	if err != nil {
		_, _, _ = procSendMessageW.Call(ui.progress, pbmSetPos, 0, 0)
		if err == ErrCanceled {
			setWinText(ui.lblStatus, "تم إلغاء العملية.")
			return
		}
		setWinText(ui.lblStatus, "حدث خطأ أثناء إنشاء ملف الأيزو.")
		showMsgBox(ui.hwnd, err.Error(), "خطأ", mbIconError)
		return
	}

	_, _, _ = procSendMessageW.Call(ui.progress, pbmSetPos, 1000, 0)
	_, _, _ = procEnableWindow.Call(ui.btnExplore, 1)
	setWinText(ui.lblStatus, fmt.Sprintf("اكتمل بنجاح! (%d ملف، %d مجلد | الحجم: %s)", res.TotalFiles, res.TotalDirs, formatSize(res.ISOSizeBytes)))

	if isChecked(ui.chkOpenDir) {
		selectFileInExplorer(res.OutputPath)
	}

	msgText := fmt.Sprintf(
		"تم إنشاء ملف الأيزو بنجاح!\n\nالمسار:\n%s\n\nعدد الملفات: %d\nعدد المجلدات: %d\nحجم الأيزو: %s",
		res.OutputPath, res.TotalFiles, res.TotalDirs, formatSize(res.ISOSizeBytes),
	)
	showMsgBox(ui.hwnd, msgText, "اكتمل التحويل", mbIconInfo)
}

func (ui *appUI) onOpenOutputFolder() {
	ui.mu.Lock()
	out := ui.lastOutPath
	ui.mu.Unlock()
	if out == "" {
		out = strings.TrimSpace(getWinText(ui.editDst))
	}
	if out != "" {
		selectFileInExplorer(out)
	}
}

func selectFileInExplorer(path string) {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	args := fmt.Sprintf(`/select,"%s"`, abs)
	_, _, _ = procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(utf16Ptr("open"))),
		uintptr(unsafe.Pointer(utf16Ptr("explorer.exe"))),
		uintptr(unsafe.Pointer(utf16Ptr(args))),
		0,
		swShow,
	)
}

// pickFolderDialog uses modern IFileOpenDialog (Vista/Win7+) and automatically falls back to SHBrowseForFolderW on minimal Windows builds.
func pickFolderDialog(hwnd uintptr, title string) (string, bool) {
	if path, ok := pickFolderVista(hwnd, title); ok {
		return path, true
	}
	return pickFolderLegacy(hwnd, title)
}

func pickFolderVista(hwnd uintptr, title string) (string, bool) {
	var dlg uintptr
	const clsCtxInProc = 0x1
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidFileOpenDialog)),
		0,
		clsCtxInProc,
		uintptr(unsafe.Pointer(&iidIFileOpenDialog)),
		uintptr(unsafe.Pointer(&dlg)),
	)
	if uint32(hr) != 0 || dlg == 0 {
		return "", false
	}
	vt := *(*[32]uintptr)(unsafe.Pointer(*(*uintptr)(unsafe.Pointer(dlg))))
	defer syscall.Syscall(vt[2], 1, dlg, 0, 0) // Release

	var opts uint32
	r, _, _ := syscall.Syscall(vt[10], 2, dlg, uintptr(unsafe.Pointer(&opts)), 0) // GetOptions
	if uint32(r) != 0 {
		return "", false
	}
	const fosPickFolders = 0x00000020
	const fosForceFilesystem = 0x00000040
	const fosPathMustExist = 0x00000800
	opts |= fosPickFolders | fosForceFilesystem | fosPathMustExist
	_, _, _ = syscall.Syscall(vt[9], 2, dlg, uintptr(opts), 0) // SetOptions
	_, _, _ = syscall.Syscall(vt[17], 2, dlg, uintptr(unsafe.Pointer(utf16Ptr(title))), 0)

	showRet, _, _ := syscall.Syscall(vt[3], 2, dlg, hwnd, 0) // Show
	if uint32(showRet) != 0 {
		// 0x800704C7 is ERROR_CANCELLED: user intentionally canceled, no fallback needed
		if uint32(showRet) == 0x800704C7 {
			return "", true
		}
		return "", false
	}

	var shellItem uintptr
	r, _, _ = syscall.Syscall(vt[20], 2, dlg, uintptr(unsafe.Pointer(&shellItem)), 0) // GetResult
	if uint32(r) != 0 || shellItem == 0 {
		return "", false
	}
	itemVT := *(*[16]uintptr)(unsafe.Pointer(*(*uintptr)(unsafe.Pointer(shellItem))))
	defer syscall.Syscall(itemVT[2], 1, shellItem, 0, 0) // Release

	const sigdnFileSysPath = 0x80058000
	var pwsz uintptr
	r, _, _ = syscall.Syscall(itemVT[5], 3, shellItem, sigdnFileSysPath, uintptr(unsafe.Pointer(&pwsz))) // GetDisplayName
	if uint32(r) != 0 || pwsz == 0 {
		return "", false
	}
	defer procCoTaskMemFree.Call(pwsz)
	return ptrToString(pwsz), true
}

func pickFolderLegacy(hwnd uintptr, title string) (string, bool) {
	var disp [260]uint16
	bi := browseInfoW{
		HwndOwner:      hwnd,
		PszDisplayName: &disp[0],
		LpszTitle:      utf16Ptr(title),
		UlFlags:        0x0001 | 0x0010 | 0x0040, // BIF_RETURNONLYFSDIRS | BIF_EDITBOX | BIF_NEWDIALOGSTYLE
	}
	pidl, _, _ := procSHBrowseForFolderW.Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return "", false
	}
	defer procCoTaskMemFree.Call(pidl)
	var pathBuf [1024]uint16
	ok, _, _ := procSHGetPathFromIDList.Call(pidl, uintptr(unsafe.Pointer(&pathBuf[0])))
	if ok == 0 {
		return "", false
	}
	return syscall.UTF16ToString(pathBuf[:]), true
}

func saveISODialog(hwnd uintptr, defaultPath string) (string, bool) {
	var buf [1024]uint16
	if defaultPath != "" {
		u := syscall.StringToUTF16(filepath.Base(defaultPath))
		copy(buf[:len(buf)-1], u)
	}
	initDir := filepath.Dir(defaultPath)
	filter := append(syscall.StringToUTF16("ملفات ISO (*.iso)"), syscall.StringToUTF16("*.iso")...)
	filter = append(filter, 0)

	ofn := openFileNameW{
		LStructSize:     uint32(unsafe.Sizeof(openFileNameW{})),
		HwndOwner:       hwnd,
		LpstrFilter:     &filter[0],
		NFilterIndex:    1,
		LpstrFile:       &buf[0],
		NMaxFile:        uint32(len(buf)),
		LpstrInitialDir: utf16Ptr(initDir),
		LpstrTitle:      utf16Ptr("حفظ ملف الأيزو"),
		Flags:           0x00000002 | 0x00000800 | 0x00080000, // OVERWRITEPROMPT | PATHMUSTEXIST | EXPLORER
		LpstrDefExt:     utf16Ptr("iso"),
	}
	ok, _, _ := procGetSaveFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ok == 0 {
		return "", false
	}
	return syscall.UTF16ToString(buf[:]), true
}

func getSystemDPI() int32 {
	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		return 96
	}
	defer procReleaseDC.Call(0, hdc)
	dpi, _, _ := procGetDeviceCaps.Call(hdc, logPixelsX)
	if dpi < 96 {
		return 96
	}
	return int32(dpi)
}

func createUIFont(height int32, bold bool) uintptr {
	weight := uintptr(400)
	if bold {
		weight = 700
	}
	h, _, _ := procCreateFontW.Call(
		uintptr(height), 0, 0, 0,
		weight,
		0, 0, 0,
		1, // DEFAULT_CHARSET
		0, 0, 5, // CLEARTYPE_QUALITY
		0,
		uintptr(unsafe.Pointer(utf16Ptr("Segoe UI"))),
	)
	return h
}

func createCtl(exStyle uintptr, cls, text string, style uintptr, x, y, w, h int32, parent, id, hInst uintptr) uintptr {
	hwnd, _, _ := procCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(utf16Ptr(cls))),
		uintptr(unsafe.Pointer(utf16Ptr(text))),
		style,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		parent, id, hInst, 0,
	)
	return hwnd
}

func sendFont(hwnd, hFont uintptr) {
	if hwnd != 0 && hFont != 0 {
		_, _, _ = procSendMessageW.Call(hwnd, wmSetFont, hFont, 1)
	}
}

func setWinText(hwnd uintptr, s string) {
	_, _, _ = procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(utf16Ptr(s))))
}

func getWinText(hwnd uintptr) string {
	n, _, _ := procGetWindowTextLenW.Call(hwnd)
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	_, _, _ = procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return syscall.UTF16ToString(buf)
}

func isChecked(hwnd uintptr) bool {
	ret, _, _ := procSendMessageW.Call(hwnd, bmGetCheck, 0, 0)
	return ret == bstChecked
}

func showMsgBox(hwnd uintptr, text, title string, flags uintptr) int {
	ret, _, _ := procMessageBoxW.Call(
		hwnd,
		uintptr(unsafe.Pointer(utf16Ptr(text))),
		uintptr(unsafe.Pointer(utf16Ptr(title))),
		flags|mbRight|mbRtlReading,
	)
	return int(ret)
}

func utf16Ptr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func ptrToString(p uintptr) string {
	if p == 0 {
		return ""
	}
	var u16 []uint16
	for i := 0; i < 32768; i++ {
		v := *(*uint16)(unsafe.Pointer(p + uintptr(i)*2))
		if v == 0 {
			break
		}
		u16 = append(u16, v)
	}
	return syscall.UTF16ToString(u16)
}

func formatSize(b int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case b >= gb:
		return fmt.Sprintf("%.2f GB", float64(b)/float64(gb))
	case b >= mb:
		return fmt.Sprintf("%.2f MB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%d B", b)
	}
}
