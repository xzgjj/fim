package logic

import (
	"bytes"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"fim/app/file/rpc/config"
	"fim/app/file/rpc/pb"
	"fim/pkg/errno"
)

// sniffLen is the header length required by http.DetectContentType.
const sniffLen = 512

// maxFilenameRunes bounds original file names accepted from upload metadata.
const maxFilenameRunes = 255

// extMimeRules maps a lower-case extension to the sniffed/declared MIME types
// accepted for it. Every entry must also appear in the configured whitelist.
var extMimeRules = map[string][]string{
	"jpg":  {"image/jpeg"},
	"jpeg": {"image/jpeg"},
	"png":  {"image/png"},
	"gif":  {"image/gif"},
	"webp": {"image/webp"},
	"bmp":  {"image/bmp"},
	"avif": {"image/avif"},
	"heic": {"image/heic", "image/heif"},
	"heif": {"image/heif", "image/heic"},
	"tif":  {"image/tiff"},
	"tiff": {"image/tiff"},
	"mp4":  {"video/mp4"},
	"m4v":  {"video/mp4"},
	"mov":  {"video/quicktime"},
	"webm": {"video/webm", "audio/webm"},
	"mkv":  {"video/x-matroska"},
	"avi":  {"video/x-msvideo"},
	"wmv":  {"video/x-ms-wmv"},
	"flv":  {"video/x-flv"},
	"3gp":  {"video/3gpp"},
	"mpg":  {"video/mpeg"},
	"mpeg": {"video/mpeg"},
	"ts":   {"video/mp2t"},
	"mp3":  {"audio/mpeg"},
	"wav":  {"audio/wav"},
	"ogg":  {"audio/ogg", "video/ogg", "application/ogg"},
	"oga":  {"audio/ogg"},
	"opus": {"audio/ogg", "audio/opus"},
	"m4a":  {"audio/mp4", "video/mp4"},
	"aac":  {"audio/aac"},
	"pdf":  {"application/pdf"},
	"txt":  {"text/plain"},
	"md":   {"text/markdown", "text/plain"},
	"csv":  {"text/csv", "text/plain"},
	"rtf":  {"application/rtf", "text/plain"},
	"html": {"text/html", "text/plain"},
	"exe":  {"application/vnd.microsoft.portable-executable"},
	"rar":  {"application/vnd.rar"},
	"7z":   {"application/x-7z-compressed"},
	"zip":  {"application/zip"},
	"doc":  {"application/msword", "application/x-ole-storage"},
	"xls":  {"application/vnd.ms-excel", "application/x-ole-storage"},
	"ppt":  {"application/vnd.ms-powerpoint", "application/x-ole-storage"},
	"docx": {"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "application/zip"},
	"xlsx": {"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "application/zip"},
	"pptx": {"application/vnd.openxmlformats-officedocument.presentationml.presentation", "application/zip"},
}

var mimeAliases = map[string]string{
	"image/jpg":                    "image/jpeg",
	"image/pjpeg":                  "image/jpeg",
	"image/x-png":                  "image/png",
	"image/x-ms-bmp":               "image/bmp",
	"image/x-tiff":                 "image/tiff",
	"image/heic-sequence":          "image/heic",
	"image/heix":                   "image/heic",
	"image/heif-sequence":          "image/heif",
	"audio/mp3":                    "audio/mpeg",
	"audio/x-wav":                  "audio/wav",
	"audio/wave":                   "audio/wav",
	"audio/vnd.wave":               "audio/wav",
	"audio/x-ogg":                  "audio/ogg",
	"audio/x-m4a":                  "audio/mp4",
	"video/matroska":               "video/x-matroska",
	"video/avi":                    "video/x-msvideo",
	"video/msvideo":                "video/x-msvideo",
	"video/x-msvideo":              "video/x-msvideo",
	"video/x-ms-asf":               "video/x-ms-wmv",
	"video/ms-wmv":                 "video/x-ms-wmv",
	"application/x-zip-compressed": "application/zip",
	"application/x-msdownload":     "application/vnd.microsoft.portable-executable",
	"application/x-dosexec":        "application/vnd.microsoft.portable-executable",
	"application/x-rar-compressed": "application/vnd.rar",
	"application/x-rar":            "application/vnd.rar",
	"text/x-markdown":              "text/markdown",
	"application/csv":              "text/csv",
	"text/rtf":                     "application/rtf",
	"application/x-rtf":            "application/rtf",
}

// NormalizeMime lower-cases a MIME value, strips parameters and folds common
// aliases so sniffed and declared values can be compared.
func NormalizeMime(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if parsed, _, err := mime.ParseMediaType(raw); err == nil {
		raw = parsed
	}
	raw = strings.ToLower(raw)
	if alias, ok := mimeAliases[raw]; ok {
		return alias
	}
	return raw
}

// ExtOf returns the lower-case extension without the leading dot.
func ExtOf(filename string) string {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(strings.ReplaceAll(filename, "\\", "/")), "."))
	if len(ext) > 16 {
		return ""
	}
	for _, r := range ext {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return ""
		}
	}
	return ext
}

// SanitizeName keeps only the base display name, strips control characters,
// path separators and leading/trailing dots/spaces, and truncates to 100 runes.
func SanitizeName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if idx := strings.LastIndex(name, "/"); idx >= 0 {
		name = name[idx+1:]
	}
	var b strings.Builder
	for _, r := range name {
		if unicode.IsControl(r) || r == '/' || r == '\\' || r == 0 {
			continue
		}
		b.WriteRune(r)
	}
	cleaned := strings.Trim(b.String(), " .\t")
	if cleaned == "" {
		return "file"
	}
	const maxRunes = 100
	if utf8.RuneCountInString(cleaned) > maxRunes {
		ext := path.Ext(cleaned)
		if len(ext) > 16 {
			ext = ""
		}
		base := []rune(strings.TrimSuffix(cleaned, ext))
		keep := maxRunes - utf8.RuneCountInString(ext)
		if keep < 1 {
			keep = 1
		}
		if len(base) > keep {
			base = base[:keep]
		}
		cleaned = string(base) + ext
	}
	if len(cleaned) > 255 {
		cleaned = cleaned[:255]
	}
	return cleaned
}

// SniffMime detects the MIME type from the leading bytes, extending the
// standard sniffer with container magic needed by media uploads.
func SniffMime(head []byte) string {
	if custom := sniffMagic(head); custom != "" {
		return custom
	}
	detected := NormalizeMime(detectStd(head))
	if detected == "application/ogg" && bytes.HasPrefix(head, []byte("OggS")) {
		return "audio/ogg"
	}
	return detected
}

func detectStd(head []byte) string {
	if len(head) > sniffLen {
		head = head[:sniffLen]
	}
	return http.DetectContentType(head)
}

func sniffMagic(head []byte) string {
	if detected := sniffFTyp(head); detected != "" {
		return detected
	}
	if detected := sniffBinaryMagic(head); detected != "" {
		return detected
	}
	if detected := sniffVideoMagic(head); detected != "" {
		return detected
	}
	switch {
	case bytes.HasPrefix(head, []byte("ID3")):
		return "audio/mpeg"
	case len(head) >= 2 && head[0] == 0xFF && head[1]&0xF6 == 0xF0:
		return "audio/aac"
	case isTIFFHead(head):
		return "image/tiff"
	case bytes.HasPrefix(head, oleMagic):
		return "application/x-ole-storage"
	}
	return ""
}

func sniffBinaryMagic(head []byte) string {
	switch {
	case len(head) >= 2 && head[0] == 'M' && head[1] == 'Z':
		return "application/vnd.microsoft.portable-executable"
	case bytes.HasPrefix(head, []byte("Rar!\x1a\x07")):
		return "application/vnd.rar"
	case bytes.HasPrefix(head, []byte{'7', 'z', 0xBC, 0xAF, 0x27, 0x1C}):
		return "application/x-7z-compressed"
	default:
		return ""
	}
}

func sniffVideoMagic(head []byte) string {
	switch {
	case bytes.HasPrefix(head, ebmlMagic):
		if bytes.Contains(head, []byte("matroska")) {
			return "video/x-matroska"
		}
		return "video/webm"
	case isWaveHead(head):
		return "audio/wav"
	case isAviHead(head):
		return "video/x-msvideo"
	case bytes.HasPrefix(head, []byte("FLV")):
		return "video/x-flv"
	case bytes.HasPrefix(head, asfMagic):
		return "video/x-ms-wmv"
	case bytes.HasPrefix(head, mpegPSMagic):
		return "video/mpeg"
	case isTransportStream(head):
		return "video/mp2t"
	}
	return ""
}

var (
	oleMagic    = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}
	ebmlMagic   = []byte{0x1A, 0x45, 0xDF, 0xA3}
	asfMagic    = []byte{0x30, 0x26, 0xB2, 0x75, 0x8E, 0x66, 0xCF, 0x11}
	mpegPSMagic = []byte{0x00, 0x00, 0x01, 0xBA}
)

var ftypBrands = map[string]string{
	"avif": "image/avif",
	"avis": "image/avif",
	"heic": "image/heic",
	"heix": "image/heic",
	"hevc": "image/heic",
	"hevx": "image/heic",
	"mif1": "image/heif",
	"msf1": "image/heif",
	"heif": "image/heif",
	"M4A ": "audio/mp4",
	"M4B ": "audio/mp4",
	"M4P ": "audio/mp4",
	"qt  ": "video/quicktime",
}

func sniffFTyp(head []byte) string {
	if len(head) < 12 || !bytes.Equal(head[4:8], []byte("ftyp")) {
		return ""
	}
	brand := string(head[8:12])
	if known, ok := ftypBrands[brand]; ok {
		return known
	}
	if prefix := brand[:3]; prefix == "3gp" || prefix == "3g2" {
		return "video/3gpp"
	}
	return "video/mp4"
}

func isWaveHead(head []byte) bool {
	return len(head) >= 12 && bytes.HasPrefix(head, []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WAVE"))
}

func isAviHead(head []byte) bool {
	return len(head) >= 12 && bytes.HasPrefix(head, []byte("RIFF")) && bytes.Equal(head[8:12], []byte("AVI "))
}

func isTIFFHead(head []byte) bool {
	if len(head) < 4 {
		return false
	}
	return (head[0] == 'I' && head[1] == 'I' && head[2] == 0x2A && head[3] == 0x00) ||
		(head[0] == 'M' && head[1] == 'M' && head[2] == 0x00 && head[3] == 0x2A)
}

func isTransportStream(head []byte) bool {
	return len(head) > 188 && head[0] == 0x47 && head[188] == 0x47
}

// ValidateUploadMeta checks the structural metadata sent before streaming.
func ValidateUploadMeta(meta *pb.UploadMeta, cfg config.FileOptions) error {
	if meta == nil {
		return errno.New(errno.InvalidParam, "缺少文件元数据")
	}
	if meta.UploaderID <= 0 {
		return errno.New(errno.InvalidParam, "上传者无效")
	}
	if strings.TrimSpace(meta.Filename) == "" || utf8.RuneCountInString(meta.Filename) > maxFilenameRunes {
		return errno.New(errno.InvalidParam, "文件名不合法")
	}
	if meta.Category < 1 || meta.Category > 5 {
		return errno.New(errno.InvalidParam, "文件分类无效")
	}
	ext := ExtOf(meta.Filename)
	if ext == "" {
		return errno.New(errno.FileTypeNotAllowed, "文件类型不允许")
	}
	if !containsFold(cfg.ExtWhitelist, ext) || len(extMimeRules[ext]) == 0 {
		return errno.New(errno.FileTypeNotAllowed, "文件类型不允许")
	}
	declared := resolveDeclaredMime(meta.DeclaredMime, ext)
	if declared == "" || !containsFold(cfg.MimeWhitelist, declared) {
		return errno.New(errno.FileTypeNotAllowed, "文件类型不允许")
	}
	if !mimeMatchesExt(declared, ext) {
		return errno.New(errno.FileTypeNotAllowed, "文件类型不允许")
	}
	return nil
}

func resolveDeclaredMime(raw, ext string) string {
	declared := NormalizeMime(raw)
	// Prefer the extension rule table over Go's platform mime database: on
	// Windows the registry mapping for extensions such as .md/.ts can be
	// missing or unrelated to the media types this service accepts.
	generic := declared == "" || declared == "application/octet-stream"
	container := declared == "application/zip" || declared == "application/x-ole-storage"
	if generic || container {
		if rules := extMimeRules[ext]; len(rules) > 0 && (generic || rules[0] != declared) {
			return rules[0]
		}
	}
	// Browsers often report text/plain for Markdown, HTML, CSV and RTF; prefer
	// the extension's canonical type only when text/plain is valid for it.
	if declared == "text/plain" && mimeMatchesExt("text/plain", ext) {
		return extMimeRules[ext][0]
	}
	return declared
}

// ValidateContent verifies the sniffed MIME and extension against the
// whitelists and each other, returning the sanitized name and final MIME.
func ValidateContent(head []byte, filename, declaredRaw string, category int8, cfg config.FileOptions) (string, string, error) {
	name := SanitizeName(filename)
	ext := ExtOf(name)
	if ext == "" || !containsFold(cfg.ExtWhitelist, ext) || len(extMimeRules[ext]) == 0 {
		return "", "", errno.New(errno.FileTypeNotAllowed, "文件类型不允许")
	}
	sniffed := SniffMime(head)
	if sniffed == "" || !containsFold(cfg.MimeWhitelist, sniffed) {
		return "", "", errno.New(errno.FileTypeNotAllowed, "文件类型不允许")
	}
	declared := resolveDeclaredMime(declaredRaw, ext)
	if declared == "" || !containsFold(cfg.MimeWhitelist, declared) {
		return "", "", errno.New(errno.FileTypeNotAllowed, "文件类型不允许")
	}
	if !mimeMatchesExt(sniffed, ext) || !mimeMatchesExt(declared, ext) {
		return "", "", errno.New(errno.FileTypeNotAllowed, "文件类型不允许")
	}
	if !compatibleMime(sniffed, declared) {
		return "", "", errno.New(errno.FileTypeNotAllowed, "文件类型不允许")
	}
	// Container formats such as OOXML (zip) and legacy Office (OLE) sniff
	// only as their container. Keep the declared, extension-verified MIME so
	// downloads preserve the real type.
	finalMime := declared
	if !categoryAllows(category, finalMime, declared, ext) {
		return "", "", errno.New(errno.FileTypeNotAllowed, "文件类型与分类不匹配")
	}
	return name, finalMime, nil
}

func mimeMatchesExt(mimeType, ext string) bool {
	for _, allowed := range extMimeRules[ext] {
		if allowed == mimeType {
			return true
		}
	}
	return false
}

func compatibleMime(sniffed, declared string) bool {
	if sniffed == declared {
		return true
	}
	if compatibleSharedContainer(sniffed, declared) {
		return true
	}
	if sniffed == "audio/ogg" && (declared == "application/ogg" || declared == "video/ogg") {
		return true
	}
	if (sniffed == "image/heic" && declared == "image/heif") || (sniffed == "image/heif" && declared == "image/heic") {
		return true
	}
	if sniffed != "text/plain" {
		return false
	}
	return declared == "text/markdown" || declared == "text/csv" ||
		declared == "application/rtf" || declared == "text/html"
}

// compatibleSharedContainer accepts formats that share a container signature
// (WebM audio/video, MP4 audio/video, OLE documents, OOXML zip containers).
func compatibleSharedContainer(sniffed, declared string) bool {
	switch sniffed {
	case "video/webm":
		return declared == "audio/webm"
	case "video/mp4":
		return declared == "audio/mp4"
	case "audio/mp4":
		return declared == "video/mp4"
	case "application/x-ole-storage":
		return declared == "application/msword" ||
			declared == "application/vnd.ms-excel" ||
			declared == "application/vnd.ms-powerpoint"
	case "application/zip":
		return declared == "application/vnd.openxmlformats-officedocument.wordprocessingml.document" ||
			declared == "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" ||
			declared == "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	}
	return false
}

func categoryAllows(category int8, finalMime, declared, ext string) bool {
	switch category {
	case 1, 5:
		return strings.HasPrefix(finalMime, "image/") && strings.HasPrefix(declared, "image/")
	case 2:
		// File messages accept documents, archives, executables and audio files;
		// only images/videos keep their dedicated media categories.
		return !strings.HasPrefix(finalMime, "image/") &&
			!strings.HasPrefix(finalMime, "video/")
	case 3:
		audioSniff := strings.HasPrefix(finalMime, "audio/") ||
			(ext == "webm" && finalMime == "video/webm" && declared == "audio/webm")
		return audioSniff && strings.HasPrefix(declared, "audio/")
	case 4:
		return strings.HasPrefix(finalMime, "video/") && strings.HasPrefix(declared, "video/")
	default:
		return false
	}
}

// CategoryText is a small helper used in error logs and tests.
func CategoryText(category int8) string {
	return "category=" + strconv.Itoa(int(category))
}

func containsFold(list []string, target string) bool {
	for _, item := range list {
		if strings.EqualFold(strings.TrimSpace(item), target) {
			return true
		}
	}
	return false
}
