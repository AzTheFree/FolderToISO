# FolderToISO (ضاغط المجلدات إلى ISO)

أداة خفيفة بمجلد واحد وملف تنفيذي وحيد مبنية بلغة **Go** (بواجهة Win32 أصلية بدون أي اعتماديات خارجية)، تقوم بتحويل مجلدات التطبيقات والملفات إلى صور **ISO 9660 + Joliet (UTF-16BE)** قابلة للتركيب والفتح للقراءة فقط مع دعم كامل للغة العربية.

## المميزات
- **ملف تنفيذي واحد مستقل (`FolderToISO.exe`)** بحجم ~1.6 MB دون الحاجة لتثبيت `.NET` أو `WebView2` أو `Git` أو أي أدوات مساعدة.
- **يعمل على ويندوز 7 والنسخ المصغرة (Windows Lite / PE)** حتى ويندوز 10 و11 (مبني بـ Go 1.20 مع `CGO_ENABLED=0` واستيراد قياسي من `kernel32.dll` فقط، مع تراجع تلقائي من `IFileOpenDialog` إلى `SHBrowseForFolderW`).
- **دعم كامل للغة العربية (Joliet UCS-2 Level 3 / UTF-16BE):** أسماء الملفات والمجلدات، عنوان القرص (`Volume Label`)، المسارات الطويلة، المجلدات الفارغة، والملفات الأكبر من 4 GiB (`ISO 9660 Level 3 Multi-Extent`).
- **دعم السحب والإفلات** (إفلات المجلد على النافذة أو على ملف `FolderToISO.exe`) ووضع سطر الأوامر (`-cli`).

## الاستخدام
### الواجهة الرسومية
1. شغّل `FolderToISO.exe` (أو اسحب أي مجلد وأفلته على الأيقونة أو داخل النافذة).
2. اختر المجلد المصدر ومسار حفظ ملف `.iso` (يتم اقتراحهما تلقائياً).
3. اضغط **إنشاء ملف ISO**.

### سطر الأوامر (`-cli`)
```cmd
FolderToISO.exe -cli "C:\Path\To\AppFolder" "D:\Output\App.iso" -label "اسم_القرص"
```

## البناء من المصدر
يتطلب **Go 1.20** (لضمان التوافق مع ويندوز 7):
```cmd
set CGO_ENABLED=0
go test -v ./...
go build -ldflags="-H=windowsgui -s -w" -o FolderToISO.exe .
```

لبناء نسخة 32-بت (`x86`):
```cmd
set CGO_ENABLED=0
set GOARCH=386
go build -ldflags="-H=windowsgui -s -w" -o FolderToISO_x86.exe .
```
