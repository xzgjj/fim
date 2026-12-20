package file_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	convpb "fim/app/conversation/rpc/pb"
	"fim/app/file/rpc/config"
	"fim/app/file/rpc/logic"
	"fim/app/file/rpc/model"
	filepb "fim/app/file/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/oss"
	"fim/pkg/outbox"
)

func needTrue(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Fatalf(format, args...)
	}
}

func needEq[T comparable](t *testing.T, got, want T, what string) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %v want %v", what, got, want)
	}
}

func needNoErr(t *testing.T, err error, what string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

func needCode(t *testing.T, err error, want errno.Code, what string) {
	t.Helper()
	if code := errno.CodeOf(err); code != want {
		t.Fatalf("%s: code=%d want=%d err=%v", what, code, want, err)
	}
}

type memStore struct {
	mu       sync.Mutex
	rows     map[uint64]*model.FileObject
	events   []outbox.Event
	insertEr error
	getEr    error
	markEr   error
	listEr   error
	purgeEr  error
}

func newStore() *memStore { return &memStore{rows: map[uint64]*model.FileObject{}} }

func (s *memStore) InsertWithOutbox(_ context.Context, row *model.FileObject, ev outbox.Event) error {
	if s.insertEr != nil {
		return s.insertEr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *row
	s.rows[row.ID] = &cp
	s.events = append(s.events, ev)
	return nil
}

func (s *memStore) GetByID(_ context.Context, id uint64) (*model.FileObject, error) {
	if s.getEr != nil {
		return nil, s.getEr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.rows[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	cp := *row
	return &cp, nil
}

func (s *memStore) GetByIDs(_ context.Context, ids []uint64) ([]model.FileObject, error) {
	if s.getEr != nil {
		return nil, s.getEr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.FileObject, 0, len(ids))
	for _, id := range ids {
		if row, ok := s.rows[id]; ok {
			out = append(out, *row)
		}
	}
	return out, nil
}

func (s *memStore) MarkDeletedWithOutbox(_ context.Context, id uint64, now time.Time, ev outbox.Event) error {
	if s.markEr != nil {
		return s.markEr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.rows[id]
	if !ok {
		return model.ErrNotFound
	}
	row.Status = model.StatusDeleted
	row.UpdatedAt = now
	s.events = append(s.events, ev)
	return nil
}

func (s *memStore) ListDeletedUnpurged(_ context.Context, limit int) ([]model.FileObject, error) {
	if s.listEr != nil {
		return nil, s.listEr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []model.FileObject{}
	for _, row := range s.rows {
		if row.Status == model.StatusDeleted && row.ObjectPurged == 0 {
			out = append(out, *row)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (s *memStore) MarkObjectPurged(_ context.Context, id uint64, now time.Time) error {
	if s.purgeEr != nil {
		return s.purgeEr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.rows[id]
	if !ok {
		return model.ErrNotFound
	}
	row.ObjectPurged = 1
	row.UpdatedAt = now
	return nil
}

type fakeOSS struct {
	mu       sync.Mutex
	objects  map[string][]byte
	removed  []string
	putErr   error
	rmErr    error
	presignE error
}

func newOSS() *fakeOSS { return &fakeOSS{objects: map[string][]byte{}} }

func (o *fakeOSS) PutObject(_ context.Context, bucket, key string, r io.Reader, _ int64, _ string) error {
	if o.putErr != nil {
		_, _ = io.Copy(io.Discard, r)
		return o.putErr
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	o.mu.Lock()
	o.objects[bucket+"/"+key] = data
	o.mu.Unlock()
	return nil
}

func (o *fakeOSS) RemoveObject(_ context.Context, bucket, key string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.rmErr != nil {
		return o.rmErr
	}
	o.removed = append(o.removed, bucket+"/"+key)
	delete(o.objects, bucket+"/"+key)
	return nil
}

func (o *fakeOSS) PresignGet(bucket, key string, ttl time.Duration, _ string, now time.Time) (string, time.Time, error) {
	if o.presignE != nil {
		return "", time.Time{}, o.presignE
	}
	return "https://oss.test/" + bucket + "/" + key + "?sig=1", now.Add(ttl), nil
}

func (o *fakeOSS) PresignDownload(bucket, key string, ttl time.Duration, _ string, filename string, now time.Time) (string, time.Time, error) {
	if o.presignE != nil {
		return "", time.Time{}, o.presignE
	}
	return "https://oss.test/" + bucket + "/" + key + "?download=" + filename, now.Add(ttl), nil
}

func (o *fakeOSS) EnsureBucket(_ context.Context, _ string) error { return nil }

type fakeConv struct {
	allow      bool
	referenced bool
	canErr     error
	refErr     error
	lastCan    *convpb.CanAccessFileReq
	lastRef    *convpb.IsFileReferencedReq
}

func (c *fakeConv) CanAccessFile(_ context.Context, req *convpb.CanAccessFileReq) (*convpb.CanAccessFileResp, error) {
	c.lastCan = req
	if c.canErr != nil {
		return nil, c.canErr
	}
	return &convpb.CanAccessFileResp{Allowed: c.allow}, nil
}

func (c *fakeConv) IsFileReferenced(_ context.Context, req *convpb.IsFileReferencedReq) (*convpb.IsFileReferencedResp, error) {
	c.lastRef = req
	if c.refErr != nil {
		return nil, c.refErr
	}
	return &convpb.IsFileReferencedResp{Referenced: c.referenced}, nil
}

type fakeStream struct {
	ctx    context.Context
	chunks []*filepb.UploadChunk
	idx    int
	recvEr error
	resp   *filepb.UploadResp
	sendEr error
}

func (s *fakeStream) Context() context.Context {
	if s.ctx == nil {
		return context.Background()
	}
	return s.ctx
}

func (s *fakeStream) Recv() (*filepb.UploadChunk, error) {
	if s.idx < len(s.chunks) {
		c := s.chunks[s.idx]
		s.idx++
		return c, nil
	}
	if s.recvEr != nil {
		return nil, s.recvEr
	}
	return nil, io.EOF
}

func (s *fakeStream) SendAndClose(resp *filepb.UploadResp) error {
	s.resp = resp
	return s.sendEr
}

func testOptions(store model.Store, objectStore oss.Store, conv logic.ConversationClient) logic.Options {
	return logic.Options{
		Store: store, OSS: objectStore, Conv: conv,
		IDs: func() int64 { return 101 },
		Now: func() time.Time { return time.Unix(1700000000, 0) },
		Config: config.FileOptions{
			Bucket: "fim-private", MaxSize: 1024, VideoMaxSize: 2048, URLTTL: 5 * time.Minute, ChunkSize: 64,
			UploadTimeout: 10 * time.Second,
			MimeWhitelist: []string{
				"image/png", "image/jpeg", "image/avif", "image/heic", "image/heif",
				"text/plain", "text/markdown", "application/rtf", "application/zip",
				"text/html", "application/pdf",
				"application/msword", "application/vnd.ms-excel", "application/vnd.ms-powerpoint",
				"application/x-ole-storage",
				"application/vnd.openxmlformats-officedocument.wordprocessingml.document",
				"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
				"application/vnd.openxmlformats-officedocument.presentationml.presentation",
				"application/vnd.microsoft.portable-executable", "application/vnd.rar", "application/x-7z-compressed",
				"audio/mpeg", "audio/wav", "audio/ogg", "audio/opus", "audio/aac",
				"audio/webm", "video/webm", "video/mp4", "video/x-matroska", "audio/mp4",
			},
			ExtWhitelist: []string{
				"png", "jpg", "avif", "heic", "heif", "txt", "md", "rtf", "zip", "html",
				"pdf", "doc", "xls", "ppt", "docx", "xlsx", "pptx", "exe", "rar", "7z",
				"mp3", "wav", "ogg", "opus", "aac", "webm", "mp4", "mkv", "m4a",
			},
			Producer:        "file",
			CleanupInterval: time.Hour, CleanupBatch: 10,
		},
	}
}

var pngBytes = append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13}, []byte("IHDR-test-payload")...)

func newService(t *testing.T, store model.Store, o oss.Store, conv logic.ConversationClient) *logic.Service {
	t.Helper()
	svc, err := logic.New(testOptions(store, o, conv))
	needNoErr(t, err, "logic.New")
	return svc
}

func uploadChunks(meta *filepb.UploadMeta, data []byte) []*filepb.UploadChunk {
	chunks := []*filepb.UploadChunk{{Meta: meta}}
	for len(data) > 0 {
		n := 128
		if n > len(data) {
			n = len(data)
		}
		chunks = append(chunks, &filepb.UploadChunk{Data: data[:n]})
		data = data[n:]
	}
	return chunks
}

func uploadCode(t *testing.T, stream *fakeStream) errno.Code {
	t.Helper()
	needTrue(t, stream.resp != nil, "nil upload resp")
	return errno.Code(stream.resp.Code)
}

func runUpload(t *testing.T, svc *logic.Service, meta *filepb.UploadMeta, data []byte) *fakeStream {
	t.Helper()
	stream := &fakeStream{chunks: uploadChunks(meta, data)}
	_ = svc.Upload(stream)
	return stream
}

func TestNewValidatesOptions(t *testing.T) {
	base := testOptions(newStore(), newOSS(), nil)
	_, err := logic.New(base)
	needNoErr(t, err, "valid options")
	_, err = logic.New(logic.Options{})
	needTrue(t, err != nil, "empty options must fail")
	cases := []func(*logic.Options){
		func(op *logic.Options) { op.Config.Bucket = "" },
		func(op *logic.Options) { op.Config.MaxSize = 0 },
		func(op *logic.Options) { op.Config.ChunkSize = 0 },
		func(op *logic.Options) { op.Config.URLTTL = 0 },
		func(op *logic.Options) { op.Config.UploadTimeout = 0 },
		func(op *logic.Options) { op.Config.Producer = "" },
		func(op *logic.Options) { op.Config.CleanupInterval = 0 },
		func(op *logic.Options) { op.Config.CleanupBatch = 0 },
		func(op *logic.Options) { op.Config.MimeWhitelist = nil },
		func(op *logic.Options) { op.Config.ExtWhitelist = nil },
	}
	for i, mutate := range cases {
		op := base
		mutate(&op)
		_, err := logic.New(op)
		needTrue(t, err != nil, "case %d: invalid config accepted", i)
	}
	op := base
	op.Now = nil
	op.Logger = nil
	_, err = logic.New(op)
	needNoErr(t, err, "defaults")
}

func TestUploadSuccessStreamsAndPersists(t *testing.T) {
	store, object, conv := newStore(), newOSS(), &fakeConv{}
	svc := newService(t, store, object, conv)
	meta := &filepb.UploadMeta{Filename: "../dir/照片.png", DeclaredMime: "image/png", Category: 1, UploaderID: 7}
	stream := runUpload(t, svc, meta, pngBytes)
	needTrue(t, stream.resp != nil, "upload resp")
	needEq(t, errno.Code(stream.resp.Code), errno.Code(0), "upload code")
	needEq(t, stream.resp.FileID, int64(101), "fileId")
	needEq(t, stream.resp.Name, "照片.png", "name")
	needEq(t, stream.resp.Mime, "image/png", "mime")
	needEq(t, stream.resp.Size, int64(len(pngBytes)), "size")
	needTrue(t, stream.resp.URL != "", "missing signed url")
	needTrue(t, stream.resp.ExpiresAt != 0, "missing expiresAt")
	row := store.rows[101]
	needTrue(t, row != nil, "row not stored")
	needEq(t, int(row.Status), int(model.StatusActive), "status")
	needEq(t, int(row.Category), 1, "category")
	needEq(t, int(row.UploaderID), 7, "uploader")
	needEq(t, len(row.Sha256), 64, "sha256 length")
	leaks := strings.Contains(row.ObjectKey, "照片") || strings.Contains(row.ObjectKey, "dir") || strings.Contains(row.ObjectKey, "/")
	needTrue(t, !leaks, "object key leaks info: %q", row.ObjectKey)
	needEq(t, len(row.ObjectKey), 36, "uuid key length")
	needEq(t, len(store.events), 1, "outbox count")
	needEq(t, store.events[0].EventType, "file.uploaded", "event type")
	needEq(t, store.events[0].Topic, logic.TopicIMEventFile, "event topic")
	needTrue(t, bytes.Equal(object.objects["fim-private/"+row.ObjectKey], pngBytes), "stored object mismatch")
}

func TestUploadMetaErrorPaths(t *testing.T) {
	meta := &filepb.UploadMeta{Filename: "a.png", DeclaredMime: "image/png", Category: 1, UploaderID: 7}
	svc := newService(t, newStore(), newOSS(), &fakeConv{})
	stream := &fakeStream{chunks: []*filepb.UploadChunk{{}}}
	_ = svc.Upload(stream)
	needEq(t, uploadCode(t, stream), errno.Code(errno.InvalidParam), "missing meta")
	stream = &fakeStream{}
	_ = svc.Upload(stream)
	needEq(t, uploadCode(t, stream), errno.Code(errno.InvalidParam), "nil first")
	store, object := newStore(), newOSS()
	stream = runUpload(t, newService(t, store, object, &fakeConv{}), meta, nil)
	needEq(t, uploadCode(t, stream), errno.Code(errno.InvalidParam), "empty file")
	needEq(t, len(store.rows), 0, "empty residue rows")
	needEq(t, len(object.objects), 0, "empty residue objects")
	bad := &filepb.UploadMeta{Filename: "", DeclaredMime: "image/png", Category: 1, UploaderID: 7}
	stream = runUpload(t, newService(t, newStore(), newOSS(), &fakeConv{}), bad, pngBytes)
	needEq(t, uploadCode(t, stream), errno.Code(errno.InvalidParam), "empty filename")
}

func TestUploadTooLarge(t *testing.T) {
	meta := &filepb.UploadMeta{Filename: "a.png", DeclaredMime: "image/png", Category: 1, UploaderID: 7}
	store, object := newStore(), newOSS()
	stream := runUpload(t, newService(t, store, object, &fakeConv{}), meta, bytes.Repeat([]byte("x"), 2000))
	needEq(t, uploadCode(t, stream), errno.Code(errno.FileTooLarge), "oversize code")
	needEq(t, len(store.rows), 0, "oversize rows")
	needEq(t, len(object.objects), 0, "oversize objects")

	// Videos use the larger category-specific ceiling while documents keep MaxSize.
	videoMeta := &filepb.UploadMeta{Filename: "clip.mp4", DeclaredMime: "video/mp4", Category: 4, UploaderID: 7}
	videoHead := []byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}
	videoData := append(append([]byte{}, videoHead...), bytes.Repeat([]byte("v"), 1800)...)
	store, object = newStore(), newOSS()
	stream = runUpload(t, newService(t, store, object, &fakeConv{}), videoMeta, videoData)
	needEq(t, uploadCode(t, stream), errno.Code(0), "video under videoMaxSize")
	needEq(t, len(store.rows), 1, "video row")
	fileMeta := &filepb.UploadMeta{Filename: "clip.mp4", DeclaredMime: "video/mp4", Category: 2, UploaderID: 7}
	store, object = newStore(), newOSS()
	stream = runUpload(t, newService(t, store, object, &fakeConv{}), fileMeta, videoData)
	needEq(t, uploadCode(t, stream), errno.Code(errno.FileTooLarge), "file category stays maxSize")
	stream = &fakeStream{chunks: []*filepb.UploadChunk{{Meta: meta}}, recvEr: errors.New("boom")}
	_ = newService(t, newStore(), newOSS(), &fakeConv{}).Upload(stream)
	needEq(t, uploadCode(t, stream), errno.Code(errno.InvalidParam), "recv error")
}

func TestUploadStorageAndDBFailures(t *testing.T) {
	meta := &filepb.UploadMeta{Filename: "a.png", DeclaredMime: "image/png", Category: 1, UploaderID: 7}
	store, object := newStore(), newOSS()
	object.putErr = errors.New("s3 down")
	stream := runUpload(t, newService(t, store, object, &fakeConv{}), meta, pngBytes)
	needEq(t, uploadCode(t, stream), errno.Code(errno.UploadFailed), "put fail code")
	needEq(t, len(store.rows), 0, "put fail rows")
	object.putErr = nil
	bad := &filepb.UploadMeta{Filename: "fake.png", DeclaredMime: "image/png", Category: 1, UploaderID: 7}
	stream = runUpload(t, newService(t, store, object, &fakeConv{}), bad, []byte("plain text pretending to be png"))
	needEq(t, uploadCode(t, stream), errno.Code(errno.FileTypeNotAllowed), "mime mismatch code")
	needEq(t, len(store.rows), 0, "mismatch rows")
	needEq(t, len(object.objects), 0, "mismatch objects")
	needEq(t, len(object.removed), 1, "mismatch removed")
	_, object = newStore(), newOSS()
	object.presignE = errors.New("sign down")
	stream = runUpload(t, newService(t, newStore(), object, &fakeConv{}), meta, pngBytes)
	needEq(t, uploadCode(t, stream), errno.Code(0), "presign fail code")
	needEq(t, stream.resp.URL, "", "presign fail url")
	store, object = newStore(), newOSS()
	store.insertEr = errors.New("db down")
	stream = runUpload(t, newService(t, store, object, &fakeConv{}), meta, pngBytes)
	needEq(t, uploadCode(t, stream), errno.Code(errno.InternalError), "insert fail code")
	needEq(t, len(object.objects), 0, "insert fail objects")
	needEq(t, len(object.removed), 1, "insert fail removed")
}

func TestValidateUploadMeta(t *testing.T) {
	cfg := testOptions(nil, nil, nil).Config
	needTrue(t, logic.ValidateUploadMeta(nil, cfg) != nil, "nil meta must fail")
	cases := []struct {
		meta *filepb.UploadMeta
		code errno.Code
	}{
		{&filepb.UploadMeta{UploaderID: 7, Filename: "a.bin", DeclaredMime: "application/octet-stream", Category: 1}, errno.FileTypeNotAllowed},
		{&filepb.UploadMeta{UploaderID: 7, Filename: "a.png", DeclaredMime: "text/plain", Category: 1}, errno.FileTypeNotAllowed},
		{&filepb.UploadMeta{UploaderID: 7, Filename: "a.txt", DeclaredMime: "", Category: 2}, 0},
		{&filepb.UploadMeta{UploaderID: 7, Filename: "a.png", DeclaredMime: "image/png", Category: 9}, errno.InvalidParam},
		{&filepb.UploadMeta{Filename: "a.txt", DeclaredMime: "", Category: 2}, errno.InvalidParam}, // missing uploader (AUX-002)
	}
	for i, tc := range cases {
		err := logic.ValidateUploadMeta(tc.meta, cfg)
		if tc.code == 0 {
			needNoErr(t, err, "meta case")
			continue
		}
		needCode(t, err, tc.code, "meta case")
		_ = i
	}
}

func TestValidateContentAndHelpers(t *testing.T) {
	cfg := testOptions(nil, nil, nil).Config
	needEq(t, logic.SanitizeName("  ..\\..\\evil/\x00na\tme.png  "), "name.png", "sanitize")
	needEq(t, logic.SanitizeName("..."), "file", "sanitize fallback")
	long := strings.Repeat("a", 150) + ".png"
	got := logic.SanitizeName(long)
	needTrue(t, len([]rune(got)) <= 100 && strings.HasSuffix(got, ".png"), "long name: %q", got)
	needEq(t, logic.ExtOf("a.PNG"), "png", "ext")
	needEq(t, logic.ExtOf("a.verylongextensionname1"), "", "long ext")
	needEq(t, logic.NormalizeMime("image/jpg; charset=x"), "image/jpeg", "mime")
	needEq(t, logic.CategoryText(3), "category=3", "category text")
	webm := []byte{0x1A, 0x45, 0xDF, 0xA3, 1, 2, 3}
	_, mime, err := logic.ValidateContent(webm, "voice.webm", "audio/webm", 3, cfg)
	needNoErr(t, err, "voice webm")
	needEq(t, mime, "audio/webm", "voice mime")
	_, _, err = logic.ValidateContent(webm, "voice.webm", "audio/webm", 4, cfg)
	needCode(t, err, errno.FileTypeNotAllowed, "voice as video")
	_, _, err = logic.ValidateContent(pngBytes, "a.png", "image/png", 2, cfg)
	needCode(t, err, errno.FileTypeNotAllowed, "image as file")
	_, _, err = logic.ValidateContent(pngBytes, "a.jpg", "image/jpeg", 1, cfg)
	needCode(t, err, errno.FileTypeNotAllowed, "ext mismatch")

	// Office Open XML sniffs as zip but keeps the precise document MIME.
	docx := []byte{'P', 'K', 0x03, 0x04, 1, 2, 3, 4}
	name, mime, err := logic.ValidateContent(docx, "pc设备.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", 2, cfg)
	needNoErr(t, err, "docx upload")
	needEq(t, name, "pc设备.docx", "docx name")
	needEq(t, mime, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "docx mime")
	// Some browsers report the zip container for OOXML files; keep the precise type.
	_, mime, err = logic.ValidateContent(docx, "pc设备.docx", "application/zip", 2, cfg)
	needNoErr(t, err, "docx container mime upload")
	needEq(t, mime, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "docx container mime")
	_, mime, err = logic.ValidateContent([]byte("{\\rtf1\\ansi hello}"), "note.rtf", "text/plain", 2, cfg)
	needNoErr(t, err, "rtf upload")
	needEq(t, mime, "application/rtf", "rtf mime")
	_, mime, err = logic.ValidateContent([]byte("# 标题\n正文"), "note.md", "", 2, cfg)
	needNoErr(t, err, "markdown upload")
	needEq(t, mime, "text/markdown", "markdown mime")
	heic := []byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'h', 'e', 'i', 'c', 0}
	_, mime, err = logic.ValidateContent(heic, "IMG_0001.HEIC", "image/heic", 1, cfg)
	needNoErr(t, err, "heic upload")
	needEq(t, mime, "image/heic", "heic mime")
}

func TestValidateUploadMetaAcceptsExtendedTypes(t *testing.T) {
	cfg := testOptions(nil, nil, nil).Config
	cases := []struct{ name, mime string }{
		{"说明.md", ""},
		{"手册.html", "text/html"},
		{"安装包.exe", "application/x-msdownload"},
		{"资源.rar", "application/x-rar-compressed"},
		{"归档.7z", "application/octet-stream"},
		{"语音.mp3", "audio/mpeg"},
		{"录音.wav", "audio/x-wav"},
	}
	for _, tc := range cases {
		meta := &filepb.UploadMeta{UploaderID: 7, Filename: tc.name, DeclaredMime: tc.mime, Category: 2}
		needNoErr(t, logic.ValidateUploadMeta(meta, cfg), tc.name)
	}
}

func TestValidateContentExtendedTypes(t *testing.T) {
	cfg := testOptions(nil, nil, nil).Config
	ole := []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1, 0, 0, 0, 0}
	zipHead := []byte{'P', 'K', 0x03, 0x04, 1, 2, 3, 4}
	docxMime := "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	xlsxMime := "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	pptxMime := "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	cases := []struct {
		name     string
		filename string
		declared string
		head     []byte
		category int8
		want     string
	}{
		{"markdown", "说明.md", "", []byte("# 标题\n正文"), 2, "text/markdown"},
		{"markdown-text-plain", "readme.md", "text/plain", []byte("# hello"), 2, "text/markdown"},
		{"pdf", "report.pdf", "application/pdf", []byte("%PDF-1.7\nbody"), 2, "application/pdf"},
		{"html-tag", "index.html", "text/html", []byte("<!DOCTYPE html><html></html>"), 2, "text/html"},
		{"html-plain", "index.html", "text/plain", []byte("hello world"), 2, "text/html"},
		{"doc", "legacy.doc", "application/msword", ole, 2, "application/msword"},
		{"xls", "legacy.xls", "application/vnd.ms-excel", ole, 2, "application/vnd.ms-excel"},
		{"ppt", "legacy.ppt", "application/vnd.ms-powerpoint", ole, 2, "application/vnd.ms-powerpoint"},
		{"docx", "报告.docx", docxMime, zipHead, 2, docxMime},
		{"xlsx", "报表.xlsx", xlsxMime, zipHead, 2, xlsxMime},
		{"pptx", "演示.pptx", pptxMime, zipHead, 2, pptxMime},
		{"exe", "setup.exe", "application/x-msdownload", []byte("MZ\x90\x00payload"), 2, "application/vnd.microsoft.portable-executable"},
		{"rar", "archive.rar", "application/x-rar-compressed", []byte("Rar!\x1a\x07\x00payload"), 2, "application/vnd.rar"},
		{"7z", "archive.7z", "", []byte{'7', 'z', 0xBC, 0xAF, 0x27, 0x1C, 0}, 2, "application/x-7z-compressed"},
		{"mp3", "song.mp3", "audio/mpeg", append([]byte("ID3"), 1, 2, 3), 2, "audio/mpeg"},
		{"wav", "voice.wav", "audio/x-wav", []byte("RIFF1234WAVEdata"), 2, "audio/wav"},
	}
	for _, tc := range cases {
		name, mime, err := logic.ValidateContent(tc.head, tc.filename, tc.declared, tc.category, cfg)
		needNoErr(t, err, tc.name)
		needEq(t, name, tc.filename, tc.name+" name")
		needEq(t, mime, tc.want, tc.name+" mime")
	}
}

func TestValidateContentRejectsUnsupportedAndSpoofedTypes(t *testing.T) {
	cfg := testOptions(nil, nil, nil).Config
	cases := []struct {
		name     string
		filename string
		declared string
		head     []byte
	}{
		{"unsupported-bin", "a.bin", "application/octet-stream", []byte("MZpayload")},
		{"spoofed-pdf", "fake.pdf", "application/pdf", []byte("MZ\x90\x00payload")},
		{"spoofed-exe", "fake.exe", "application/x-msdownload", []byte("plain text")},
		{"spoofed-audio", "fake.mp3", "audio/mpeg", []byte("plain text")},
	}
	for _, tc := range cases {
		_, _, err := logic.ValidateContent(tc.head, tc.filename, tc.declared, 2, cfg)
		needCode(t, err, errno.FileTypeNotAllowed, tc.name)
	}
}

func TestUploadAcceptsExtendedFileTypes(t *testing.T) {
	cases := []struct {
		filename string
		declared string
		data     []byte
		wantMime string
	}{
		{"说明.md", "", []byte("# 标题\n正文"), "text/markdown"},
		{"报告.pdf", "application/pdf", []byte("%PDF-1.7\nbody"), "application/pdf"},
		{"音频.mp3", "audio/mpeg", append([]byte("ID3"), 1, 2, 3), "audio/mpeg"},
		{"录音.wav", "audio/wav", []byte("RIFF1234WAVEdata"), "audio/wav"},
		{"工具.exe", "application/octet-stream", []byte("MZ\x90\x00payload"), "application/vnd.microsoft.portable-executable"},
		{"资源.rar", "application/octet-stream", []byte("Rar!\x1a\x07\x00payload"), "application/vnd.rar"},
		{"归档.7z", "application/octet-stream", []byte{'7', 'z', 0xBC, 0xAF, 0x27, 0x1C, 0}, "application/x-7z-compressed"},
		{"页面.html", "text/html", []byte("<!DOCTYPE html><html></html>"), "text/html"},
	}
	for _, tc := range cases {
		store, object := newStore(), newOSS()
		svc := newService(t, store, object, &fakeConv{})
		meta := &filepb.UploadMeta{Filename: tc.filename, DeclaredMime: tc.declared, Category: 2, UploaderID: 7}
		stream := runUpload(t, svc, meta, tc.data)
		needEq(t, uploadCode(t, stream), errno.Code(0), tc.filename+" code")
		needEq(t, stream.resp.Name, tc.filename, tc.filename+" name")
		needEq(t, stream.resp.Mime, tc.wantMime, tc.filename+" mime")
		needEq(t, len(store.rows), 1, tc.filename+" row")
	}
}

func TestSniffMime(t *testing.T) {
	cases := []struct {
		head []byte
		want string
	}{
		{pngBytes, "image/png"},
		{[]byte{0x1A, 0x45, 0xDF, 0xA3, 1, 2, 3}, "video/webm"},
		{append([]byte("ID3"), 1, 2), "audio/mpeg"},
		{[]byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'M', '4', 'A', ' ', 0}, "audio/mp4"},
		{[]byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'q', 't', ' ', ' ', 0}, "video/quicktime"},
		{[]byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, "video/mp4"},
		{[]byte("RIFF1234WAVE"), "audio/wav"},
		{[]byte("MZ\x90\x00payload"), "application/vnd.microsoft.portable-executable"},
		{[]byte("Rar!\x1a\x07\x00payload"), "application/vnd.rar"},
		{[]byte{'7', 'z', 0xBC, 0xAF, 0x27, 0x1C, 0}, "application/x-7z-compressed"},
		{[]byte{0xFF, 0xF1, 0}, "audio/aac"},
		{[]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1, 0}, "application/x-ole-storage"},
		{[]byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'a', 'v', 'i', 'f'}, "image/avif"},
		{[]byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'h', 'e', 'i', 'c'}, "image/heic"},
		{[]byte{'I', 'I', 0x2A, 0x00}, "image/tiff"},
		{[]byte{'R', 'I', 'F', 'F', 1, 2, 3, 4, 'A', 'V', 'I', ' '}, "video/x-msvideo"},
		{append([]byte{0x1A, 0x45, 0xDF, 0xA3}, []byte("matroska")...), "video/x-matroska"},
		{[]byte{1, 2, 3}, "application/octet-stream"},
	}
	for _, tc := range cases {
		needEq(t, logic.SniffMime(tc.head), tc.want, "sniff")
	}
}

func TestGetFilePermissions(t *testing.T) {
	store, object, conv := newStore(), newOSS(), &fakeConv{}
	row := &model.FileObject{ID: 11, UploaderID: 7, Bucket: "fim-private", ObjectKey: "obj-11", OriginalName: "a.png",
		Size: 10, Mime: "image/png", Category: 1, Status: model.StatusActive}
	store.rows[11] = row
	svc := newService(t, store, object, conv)
	ctx := context.Background()
	_, err := svc.GetFile(ctx, nil)
	needCode(t, err, errno.InvalidParam, "nil req")
	resp, err := svc.GetFile(ctx, &filepb.GetFileReq{UserID: 7, FileID: 11})
	needNoErr(t, err, "owner get")
	needTrue(t, resp.URL != "" && resp.UploaderID == 7 && resp.ExpiresAt != 0, "owner resp: %+v", resp)
	dl, err := svc.GetFile(ctx, &filepb.GetFileReq{UserID: 7, FileID: 11, Download: true})
	needNoErr(t, err, "download get")
	needTrue(t, strings.Contains(dl.URL, "?download=a.png"), "download url: %q", dl.URL)
	needTrue(t, conv.lastCan == nil, "owner must skip access check")
	conv.allow = true
	_, err = svc.GetFile(ctx, &filepb.GetFileReq{UserID: 8, FileID: 11})
	needNoErr(t, err, "member get")
	needEq(t, conv.lastCan.UserID, int64(8), "access user")
	needEq(t, conv.lastCan.FileID, int64(11), "access file")
	conv.allow = false
	_, err = svc.GetFile(ctx, &filepb.GetFileReq{UserID: 9, FileID: 11})
	needCode(t, err, errno.FileNotFound, "outsider")
	conv.canErr = errors.New("rpc down")
	_, err = svc.GetFile(ctx, &filepb.GetFileReq{UserID: 9, FileID: 11})
	needCode(t, err, errno.InternalError, "conv err")
	conv.canErr = errno.New(errno.Forbidden, "x")
	_, err = svc.GetFile(ctx, &filepb.GetFileReq{UserID: 9, FileID: 11})
	needCode(t, err, errno.Forbidden, "conv biz err")
	conv.canErr = nil
	_, err = svc.GetFile(ctx, &filepb.GetFileReq{UserID: 7, FileID: 99})
	needCode(t, err, errno.FileNotFound, "missing")
}

func TestGetFileDeletedAndFailures(t *testing.T) {
	store, object := newStore(), newOSS()
	store.rows[11] = &model.FileObject{ID: 11, UploaderID: 7, Bucket: "b", ObjectKey: "k", Status: model.StatusDeleted}
	svc := newService(t, store, object, nil)
	ctx := context.Background()
	_, err := svc.GetFile(ctx, &filepb.GetFileReq{UserID: 7, FileID: 11})
	needCode(t, err, errno.FileNotFound, "deleted")
	store.rows[11].Status = model.StatusActive
	store.rows[11].UploaderID = 8
	_, err = svc.GetFile(ctx, &filepb.GetFileReq{UserID: 7, FileID: 11})
	needTrue(t, err != nil, "nil conv must fail")
	svc = newService(t, store, object, &fakeConv{allow: true})
	object.presignE = errors.New("sign")
	_, err = svc.GetFile(ctx, &filepb.GetFileReq{UserID: 7, FileID: 11})
	needCode(t, err, errno.InternalError, "presign fail")
	object.presignE = nil
	store.getEr = errors.New("db")
	_, err = svc.GetFile(ctx, &filepb.GetFileReq{UserID: 7, FileID: 11})
	needCode(t, err, errno.InternalError, "store fail")
}

func TestGetFileMetaAndFiles(t *testing.T) {
	store, object := newStore(), newOSS()
	store.rows[1] = &model.FileObject{ID: 1, UploaderID: 7, OriginalName: "a.png", Mime: "image/png", Category: 1, Status: 1}
	store.rows[2] = &model.FileObject{ID: 2, UploaderID: 8, OriginalName: "b.txt", Mime: "text/plain", Category: 2}
	svc := newService(t, store, object, &fakeConv{})
	ctx := context.Background()
	_, err := svc.GetFileMeta(ctx, nil)
	needCode(t, err, errno.InvalidParam, "nil meta")
	meta, err := svc.GetFileMeta(ctx, &filepb.GetFileMetaReq{FileID: 1})
	needNoErr(t, err, "meta")
	needTrue(t, meta.Meta.Status == 1 && meta.Meta.UploaderID == 7, "meta data")
	_, err = svc.GetFileMeta(ctx, &filepb.GetFileMetaReq{FileID: 3})
	needCode(t, err, errno.FileNotFound, "missing meta")
	store.getEr = errors.New("db")
	_, err = svc.GetFileMeta(ctx, &filepb.GetFileMetaReq{FileID: 1})
	needCode(t, err, errno.InternalError, "meta db")
	_, err = svc.GetFiles(ctx, &filepb.GetFilesReq{FileIDs: []int64{2}})
	needCode(t, err, errno.InternalError, "files db")
	store.getEr = nil
	_, err = svc.GetFiles(ctx, nil)
	needCode(t, err, errno.InvalidParam, "nil files")
	resp, err := svc.GetFiles(ctx, &filepb.GetFilesReq{FileIDs: []int64{2, 0, 2, 1, 9}})
	needNoErr(t, err, "batch")
	needEq(t, len(resp.Files), 2, "batch count")
	needEq(t, resp.Files[0].ID, int64(2), "batch order 0")
	needEq(t, resp.Files[1].ID, int64(1), "batch order 1")
	store.listEr = errors.New("list")
	_, err = svc.CleanupOnce(ctx)
	needCode(t, err, errno.InternalError, "cleanup list")
}

func TestDeleteFileValidation(t *testing.T) {
	ctx := context.Background()
	store, object := newStore(), newOSS()
	store.rows[5] = &model.FileObject{ID: 5, UploaderID: 7, Bucket: "b", ObjectKey: "k5", OriginalName: "a.png", Mime: "image/png", Category: 1}
	object.objects["b/k5"] = []byte("x")
	conv := &fakeConv{}
	svc := newService(t, store, object, conv)
	_, err := svc.DeleteFile(ctx, nil)
	needCode(t, err, errno.InvalidParam, "nil delete")
	_, err = svc.DeleteFile(ctx, &filepb.DeleteFileReq{UserID: 8, FileID: 5})
	needCode(t, err, errno.FileNotFound, "non uploader")
	_, err = svc.DeleteFile(ctx, &filepb.DeleteFileReq{UserID: 7, FileID: 9})
	needCode(t, err, errno.FileNotFound, "missing delete")
	conv.referenced = true
	_, err = svc.DeleteFile(ctx, &filepb.DeleteFileReq{UserID: 7, FileID: 5})
	needCode(t, err, errno.Forbidden, "referenced delete")
	needEq(t, int(store.rows[5].Status), int(model.StatusActive), "referenced status")
	conv.refErr = errno.New(errno.InvalidParam, "bad")
	_, err = svc.DeleteFile(ctx, &filepb.DeleteFileReq{UserID: 7, FileID: 5})
	needCode(t, err, errno.InvalidParam, "ref biz err")
	conv.refErr = errors.New("down")
	_, err = svc.DeleteFile(ctx, &filepb.DeleteFileReq{UserID: 7, FileID: 5})
	needCode(t, err, errno.InternalError, "ref rpc err")
	conv.refErr = nil
	conv.referenced = false
	store.markEr = errors.New("mark")
	_, err = svc.DeleteFile(ctx, &filepb.DeleteFileReq{UserID: 7, FileID: 5})
	needCode(t, err, errno.InternalError, "mark err")
}

func TestDeleteFileSideEffectsAndCleanup(t *testing.T) {
	ctx := context.Background()
	store, object := newStore(), newOSS()
	store.rows[5] = &model.FileObject{ID: 5, UploaderID: 7, Bucket: "b", ObjectKey: "k5", OriginalName: "a.png", Mime: "image/png", Category: 1}
	object.objects["b/k5"] = []byte("x")
	svc := newService(t, store, object, &fakeConv{})
	object.rmErr = errors.New("rm fail")
	_, err := svc.DeleteFile(ctx, &filepb.DeleteFileReq{UserID: 7, FileID: 5})
	needCode(t, err, errno.UploadFailed, "rm fail delete")
	needTrue(t, store.rows[5].Status == model.StatusDeleted && store.rows[5].ObjectPurged == 0, "rm fail row")
	object.rmErr = nil
	purged, err := svc.CleanupOnce(ctx)
	needNoErr(t, err, "cleanup retry")
	needEq(t, purged, 1, "cleanup purged")
	needEq(t, int(store.rows[5].ObjectPurged), 1, "purged flag")
	needEq(t, len(store.events), 1, "delete events")
	needEq(t, store.events[0].EventType, "file.deleted", "delete event type")

	store, object = newStore(), newOSS()
	store.rows[5] = &model.FileObject{ID: 5, UploaderID: 7, Bucket: "b", ObjectKey: "k5"}
	svc = newService(t, store, object, &fakeConv{})
	_, err = svc.DeleteFile(ctx, &filepb.DeleteFileReq{UserID: 7, FileID: 5})
	needNoErr(t, err, "delete success")
	needEq(t, int(store.rows[5].Status), int(model.StatusDeleted), "deleted status")
	needEq(t, len(object.objects), 0, "deleted object")
	needEq(t, store.events[0].EventType, "file.deleted", "delete event")
	store.rows[6] = &model.FileObject{ID: 6, UploaderID: 7, Bucket: "b", ObjectKey: "k6"}
	noConv := newService(t, store, object, nil)
	_, err = noConv.DeleteFile(ctx, &filepb.DeleteFileReq{UserID: 7, FileID: 6})
	needCode(t, err, errno.InternalError, "nil conv delete")
}

func TestCleanupFailurePathsAndLoop(t *testing.T) {
	ctx := context.Background()
	store, object := newStore(), newOSS()
	store.rows[1] = &model.FileObject{ID: 1, Status: 1, Bucket: "b", ObjectKey: "k1"}
	store.rows[2] = &model.FileObject{ID: 2, Status: 1, Bucket: "b", ObjectKey: "k2"}
	svc := newService(t, store, object, &fakeConv{})
	object.rmErr = errors.New("down")
	n, err := svc.CleanupOnce(ctx)
	needTrue(t, n == 0 && err != nil, "rm failure should error")
	object.rmErr = nil
	store.purgeEr = errors.New("db")
	n, err = svc.CleanupOnce(ctx)
	needTrue(t, n == 0 && err != nil, "purge failure should error")
	store.purgeEr = nil
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		svc.RunCleanup(runCtx, time.Millisecond)
		close(done)
	}()
	time.Sleep(10 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("RunCleanup did not stop on cancel")
	}
}
