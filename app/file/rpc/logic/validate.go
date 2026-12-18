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

// extMimeRules maps a lower-case extension to the sniffed/declared MIME types
// accepted for it. Every entry must also appear in the configured whitelist.
var extMimeRules = map[string][]string{
	"jpg":  {"image/jpeg"},
	"jpeg": {"image/jpeg"},
	"png":  {"image/png"},
	"gif":  {"image/gif"},
	"webp": {"image/webp"},
	"bmp":  {"image/bmp"},
	"mp4":  {"video/mp4"},
	"m4v":  {"video/mp4"},
	"mov":  {"video/quicktime"},
	"webm": {"video/webm", "audio/webm"},
	"mp3":  {"audio/mpeg"},
	"wav":  {"audio/wav"},
	"ogg":  {"audio/ogg", "video/ogg", "application/ogg"},
	"oga":  {"audio/ogg"},
	"opus": {"audio/ogg", "audio/opus"},
	"m4a":  {"audio/mp4", "video/mp4"},
	"aac":  {"audio/aac"},
	"pdf":  {"application/pdf"},
	"txt":  {"text/plain"},
	"zip":  {"application/zip"},
	"doc":  {"application/msword", "application/x-ole-storage"},
	"xls":  {"application/vnd.ms-excel", "application/x-ole-storage"},
	"ppt":  {"application/vnd.ms-powerpoint", "application/x-ole-storage"},
	"docx": {"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "application/zip"},
	"xlsx": {"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "application/zip"},
	"pptx": {"application/vnd.openxmlformats-officedocument.presentationml.presentation", "application/zip"},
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
	switch raw {
	case "image/jpg", "image/pjpeg":
		return "image/jpeg"
	case "audio/mp3":
		return "audio/mpeg"
	case "audio/x-wav", "audio/wave", "audio/vnd.wave":
		return "audio/wav"
	case "audio/x-ogg":
		return "audio/ogg"
	case "video/x-matroska":
		return "video/webm"
	case "application/x-zip-compressed":
		return "application/zip"
	case "audio/x-m4a":
		return "audio/mp4"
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
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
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
	detected := NormalizeMime(detectStd(head))
	if detected != "" && detected != "application/octet-stream" {
		if detected == "application/ogg" && bytes.HasPrefix(head, []byte("OggS")) {
			return "audio/ogg"
		}
		return detected
	}
	if custom := sniffMagic(head); custom != "" {
		return custom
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
	switch {
	case bytes.HasPrefix(head, []byte{0x1A, 0x45, 0xDF, 0xA3}):
		return "video/webm"
	case isWaveHead(head):
		return "audio/wav"
	case bytes.HasPrefix(head, []byte("ID3")):
		return "audio/mpeg"
	case len(head) >= 2 && head[0] == 0xFF && head[1]&0xF6 == 0xF0:
		return "audio/aac"
	case bytes.HasPrefix(head, oleMagic):
		return "application/x-ole-storage"
	}
	return ""
}

var oleMagic = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}

func sniffFTyp(head []byte) string {
	if len(head) < 12 || !bytes.Equal(head[4:8], []byte("ftyp")) {
		return ""
	}
	switch string(head[8:12]) {
	case "M4A ", "M4B ", "M4P ":
		return "audio/mp4"
	case "qt  ":
		return "video/quicktime"
	default:
		return "video/mp4"
	}
}

func isWaveHead(head []byte) bool {
	return len(head) >= 12 && bytes.HasPrefix(head, []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WAVE"))
}

// ValidateUploadMeta checks the structural metadata sent before streaming.
func ValidateUploadMeta(meta *pb.UploadMeta, cfg config.FileOptions) error {
	if meta == nil {
		return errno.New(errno.InvalidParam, "缺少文件元数据")
	}
	if strings.TrimSpace(meta.Filename) == "" {
		return errno.New(errno.InvalidParam, "文件名不能为空")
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
	if declared == "" || declared == "application/octet-stream" {
		if known := NormalizeMime(mime.TypeByExtension("." + ext)); known != "" {
			return known
		}
		return ""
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
	finalMime := sniffed
	if category == 3 && ext == "webm" && declared == "audio/webm" {
		finalMime = "audio/webm"
	}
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
	// Audio-only WebM has the same EBML container sniffed as video/webm.
	if sniffed == "video/webm" && declared == "audio/webm" {
		return true
	}
	// MP4 containers share the ftyp header between video and audio-only files.
	if (sniffed == "video/mp4" && declared == "audio/mp4") || (sniffed == "audio/mp4" && declared == "video/mp4") {
		return true
	}
	// Legacy OLE documents share one magic across doc/xls/ppt.
	if sniffed == "application/x-ole-storage" {
		switch declared {
		case "application/msword", "application/vnd.ms-excel", "application/vnd.ms-powerpoint":
			return true
		}
	}
	// Office Open XML files are zip containers.
	if sniffed == "application/zip" {
		switch declared {
		case "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
			"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
			"application/vnd.openxmlformats-officedocument.presentationml.presentation":
			return true
		}
	}
	if sniffed == "audio/ogg" && (declared == "application/ogg" || declared == "video/ogg") {
		return true
	}
	return false
}

func categoryAllows(category int8, finalMime, declared, ext string) bool {
	switch category {
	case 1, 5:
		return strings.HasPrefix(finalMime, "image/") && strings.HasPrefix(declared, "image/")
	case 2:
		return !strings.HasPrefix(finalMime, "image/") &&
			!strings.HasPrefix(finalMime, "audio/") &&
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
