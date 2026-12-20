package oss

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	s3Algorithm      = "AWS4-HMAC-SHA256"
	s3Service        = "s3"
	s3Terminator     = "aws4_request"
	unsignedPayload  = "UNSIGNED-PAYLOAD"
	defaultPartSize  = 5 * 1024 * 1024
	maxCompleteParts = 10000
)

// S3Config configures the S3-compatible client.
type S3Config struct {
	// Endpoint is the scheme://host:port base URL (path-style addressing).
	Endpoint  string
	AccessKey string
	SecretKey string
	Region    string
	// PartSize is the multipart part buffer size; values below the S3 minimum
	// of 5 MiB are raised to 5 MiB.
	PartSize int
	// MaxPutBytes caps PutObject payloads (including size=-1 streaming
	// uploads). Zero uses a conservative 512 MiB default (PKG-002).
	MaxPutBytes int64
	Client      *http.Client
	Now         func() time.Time
}

// defaultMaxPutBytes is used when S3Config.MaxPutBytes is unset.
const defaultMaxPutBytes = 512 << 20

// S3 implements Store against MinIO/S3 using path-style requests signed with
// AWS Signature Version 4 built only on the standard library.
type S3 struct {
	endpoint    string
	accessKey   string
	secretKey   string
	region      string
	partSize    int
	maxPutBytes int64
	client      *http.Client
	now         func() time.Time
}

// NewS3 validates cfg and builds an S3 client.
func NewS3(cfg S3Config) (*S3, error) {
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, errors.New("oss: endpoint is required")
	}
	if cfg.AccessKey == "" || cfg.SecretKey == "" {
		return nil, errors.New("oss: access key and secret key are required")
	}
	region := cfg.Region
	if region == "" {
		region = "us-east-1"
	}
	partSize := cfg.PartSize
	if partSize < defaultPartSize {
		partSize = defaultPartSize
	}
	client := cfg.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	maxPut := cfg.MaxPutBytes
	if maxPut <= 0 {
		maxPut = defaultMaxPutBytes
	}
	return &S3{
		endpoint:    strings.TrimRight(cfg.Endpoint, "/"),
		accessKey:   cfg.AccessKey,
		secretKey:   cfg.SecretKey,
		region:      region,
		partSize:    partSize,
		maxPutBytes: maxPut,
		client:      client,
		now:         now,
	}, nil
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// EnsureBucket creates the private bucket when it does not exist.
func (s *S3) EnsureBucket(ctx context.Context, bucket string) error {
	if err := validBucket(bucket); err != nil {
		return err
	}
	status, _, _, err := s.do(ctx, http.MethodHead, bucket, "", nil, nil, nil)
	if err != nil {
		return err
	}
	if status == http.StatusOK {
		return nil
	}
	if status != http.StatusNotFound {
		return fmt.Errorf("oss: head bucket status %d", status)
	}
	status, body, _, err := s.do(ctx, http.MethodPut, bucket, "", nil, nil, nil)
	if err != nil {
		return err
	}
	if status == http.StatusOK || status == http.StatusConflict {
		return nil
	}
	return fmt.Errorf("oss: create bucket status %d: %s", status, summarize(body))
}

// PutObject uploads r using S3 multipart upload so memory stays bounded by
// PartSize while the payload hash of every part is known before sending.
func (s *S3) validatePut(bucket, key string, size int64) error {
	if err := validBucket(bucket); err != nil {
		return err
	}
	if key == "" {
		return errors.New("oss: object key is required")
	}
	if size < -1 {
		return errors.New("oss: invalid object size")
	}
	if size > s.maxPutBytes {
		return fmt.Errorf("oss: object size %d exceeds limit %d", size, s.maxPutBytes)
	}
	return nil
}

func (s *S3) putZeroObject(ctx context.Context, bucket, key, contentType string) error {
	headers := map[string]string{"Content-Type": contentType}
	status, body, _, err := s.do(ctx, http.MethodPut, bucket, key, []byte{}, headers, nil)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("oss: put object status %d: %s", status, summarize(body))
	}
	return nil
}

func (s *S3) PutObject(ctx context.Context, bucket, key string, r io.Reader, size int64, contentType string) error {
	if err := s.validatePut(bucket, key, size); err != nil {
		return err
	}
	if size == 0 {
		return s.putZeroObject(ctx, bucket, key, contentType)
	}
	return s.putMultipartObject(ctx, bucket, key, r, size, contentType)
}

func (s *S3) putMultipartObject(ctx context.Context, bucket, key string, r io.Reader, size int64, contentType string) error {
	limit := s.maxPutBytes
	if size > 0 {
		limit = size
	}
	uploadID, err := s.initMultipart(ctx, bucket, key, contentType)
	if err != nil {
		return err
	}
	completed := false
	defer func() {
		if !completed {
			s.abortMultipart(bucket, key, uploadID)
		}
	}()
	cr := &countingReader{r: io.LimitReader(r, limit+1)}
	partETags, err := s.uploadParts(ctx, bucket, key, uploadID, cr)
	if err != nil {
		return err
	}
	if cr.n > limit {
		return fmt.Errorf("oss: object payload exceeds limit %d", limit)
	}
	if size > 0 && cr.n != size {
		return fmt.Errorf("oss: object payload size %d does not match declared %d", cr.n, size)
	}
	if err := s.completeMultipart(ctx, bucket, key, uploadID, partETags); err != nil {
		return err
	}
	completed = true
	return nil
}

type multipartPart struct {
	PartNumber int    `xml:"PartNumber"`
	ETag       string `xml:"ETag"`
}

func (s *S3) initMultipart(ctx context.Context, bucket, key, contentType string) (string, error) {
	headers := map[string]string{}
	if contentType != "" {
		headers["Content-Type"] = contentType
	}
	status, body, _, err := s.do(ctx, http.MethodPost, bucket, key, nil, headers, url.Values{"uploads": {""}})
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("oss: initiate multipart status %d: %s", status, summarize(body))
	}
	var out struct {
		UploadID string `xml:"UploadId"`
	}
	if err := xml.Unmarshal(body, &out); err != nil || out.UploadID == "" {
		return "", errors.New("oss: invalid initiate multipart response")
	}
	return out.UploadID, nil
}

func (s *S3) uploadParts(ctx context.Context, bucket, key, uploadID string, r io.Reader) ([]multipartPart, error) {
	var parts []multipartPart
	buf := make([]byte, s.partSize)
	for partNum := 1; ; partNum++ {
		if partNum > maxCompleteParts {
			return nil, errors.New("oss: too many multipart parts")
		}
		n, err := io.ReadFull(r, buf)
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, err
		}
		if n == 0 {
			break
		}
		etag, putErr := s.uploadPart(ctx, bucket, key, uploadID, partNum, buf[:n])
		if putErr != nil {
			return nil, putErr
		}
		parts = append(parts, multipartPart{PartNumber: partNum, ETag: etag})
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			break
		}
	}
	if len(parts) == 0 {
		return nil, errors.New("oss: empty multipart body")
	}
	return parts, nil
}

func (s *S3) uploadPart(ctx context.Context, bucket, key, uploadID string, partNum int, data []byte) (string, error) {
	query := url.Values{"partNumber": {strconv.Itoa(partNum)}, "uploadId": {uploadID}}
	status, body, header, err := s.do(ctx, http.MethodPut, bucket, key, data, nil, query)
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("oss: upload part %d status %d: %s", partNum, status, summarize(body))
	}
	etag := header.Get("ETag")
	if etag == "" {
		return "", fmt.Errorf("oss: upload part %d missing ETag", partNum)
	}
	return etag, nil
}

type completeUpload struct {
	XMLName xml.Name        `xml:"CompleteMultipartUpload"`
	Xmlns   string          `xml:"xmlns,attr,omitempty"`
	Parts   []multipartPart `xml:"Part"`
}

func (s *S3) completeMultipart(ctx context.Context, bucket, key, uploadID string, parts []multipartPart) error {
	payload, err := xml.Marshal(completeUpload{Xmlns: "http://s3.amazonaws.com/doc/2006-03-01/", Parts: parts})
	if err != nil {
		return err
	}
	query := url.Values{"uploadId": {uploadID}}
	headers := map[string]string{"Content-Type": "application/xml"}
	status, body, _, err := s.do(ctx, http.MethodPost, bucket, key, payload, headers, query)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("oss: complete multipart status %d: %s", status, summarize(body))
	}
	if bytes.Contains(body, []byte("<Error>")) {
		return errors.New("oss: complete multipart returned error body")
	}
	return nil
}

func (s *S3) abortMultipart(bucket, key, uploadID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, _, _ = s.do(ctx, http.MethodDelete, bucket, key, nil, nil, url.Values{"uploadId": {uploadID}})
}

// RemoveObject issues an idempotent DELETE; 404 is treated as success.
func (s *S3) RemoveObject(ctx context.Context, bucket, key string) error {
	if err := validBucket(bucket); err != nil {
		return err
	}
	status, body, _, err := s.do(ctx, http.MethodDelete, bucket, key, nil, nil, nil)
	if err != nil {
		return err
	}
	if (status >= 200 && status < 300) || status == http.StatusNotFound {
		return nil
	}
	return fmt.Errorf("oss: remove object status %d: %s", status, summarize(body))
}

// PresignGet builds a SigV4 query-signed inline GET URL valid for ttl.
func (s *S3) PresignGet(bucket, key string, ttl time.Duration, contentType string, now time.Time) (string, time.Time, error) {
	return s.presignGet(bucket, key, ttl, contentType, "", now)
}

// PresignDownload builds a SigV4 query-signed GET URL that overrides
// Content-Disposition to attachment with the original file name.
func (s *S3) PresignDownload(bucket, key string, ttl time.Duration, contentType, filename string, now time.Time) (string, time.Time, error) {
	disposition := attachmentDisposition(filename)
	if disposition == "" {
		return "", time.Time{}, errors.New("oss: download filename is required")
	}
	return s.presignGet(bucket, key, ttl, contentType, disposition, now)
}

func attachmentDisposition(filename string) string {
	cleaned := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '/' || r == '\\' {
			return -1
		}
		return r
	}, strings.TrimSpace(filename))
	if cleaned == "" {
		cleaned = "download"
	}
	return mime.FormatMediaType("attachment", map[string]string{"filename": cleaned})
}

func (s *S3) presignGet(bucket, key string, ttl time.Duration, contentType, contentDisposition string, now time.Time) (string, time.Time, error) {
	if err := validBucket(bucket); err != nil {
		return "", time.Time{}, err
	}
	if key == "" {
		return "", time.Time{}, errors.New("oss: object key is required")
	}
	if ttl <= 0 {
		return "", time.Time{}, errors.New("oss: presign ttl must be positive")
	}
	if now.IsZero() {
		now = s.now()
	}
	expiresAt := now.Add(ttl)
	amzDate := now.UTC().Format("20060102T150405Z")
	dateStamp := now.UTC().Format("20060102")
	scope := dateStamp + "/" + s.region + "/" + s3Service + "/" + s3Terminator
	query := url.Values{}
	query.Set("X-Amz-Algorithm", s3Algorithm)
	query.Set("X-Amz-Credential", s.accessKey+"/"+scope)
	query.Set("X-Amz-Date", amzDate)
	query.Set("X-Amz-Expires", strconv.FormatInt(int64(ttl/time.Second), 10))
	query.Set("X-Amz-SignedHeaders", "host")
	if contentType != "" {
		query.Set("response-content-type", contentType)
	}
	if contentDisposition != "" {
		query.Set("response-content-disposition", contentDisposition)
	}
	canonicalQuery := canonicalQueryString(query)
	canonicalRequest := strings.Join([]string{
		http.MethodGet, s.canonicalPath(bucket, key), canonicalQuery,
		"host:" + s.host() + "\n", "host", unsignedPayload,
	}, "\n")
	signature := s.signatureWithScope(amzDate, scope, canonicalRequest)
	return s.endpoint + s.canonicalPath(bucket, key) + "?" + canonicalQuery +
		"&X-Amz-Signature=" + signature, expiresAt, nil
}

// do executes a signed S3 request with an in-memory body (nil for no body).
func (s *S3) do(ctx context.Context, method, bucket, key string, body []byte, headers map[string]string, query url.Values) (int, []byte, http.Header, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.endpoint+s.canonicalPath(bucket, key), reader)
	if err != nil {
		return 0, nil, nil, err
	}
	if query != nil {
		req.URL.RawQuery = canonicalQueryString(query)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if body != nil {
		req.ContentLength = int64(len(body))
	} else {
		req.ContentLength = 0
	}
	payloadHash := sha256Hex(body)
	now := s.now().UTC()
	amzDate := now.Format("20060102T150405Z")
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	signHeaders(req, payloadHash, amzDate, s.accessKey, s.secretKey, s.region, now.Format("20060102"))
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil {
		return resp.StatusCode, nil, resp.Header, readErr
	}
	return resp.StatusCode, data, resp.Header, nil
}

func signHeaders(req *http.Request, payloadHash, amzDate, accessKey, secretKey, region, dateStamp string) {
	headers := map[string]string{
		"host":                 req.URL.Host,
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	if ct := req.Header.Get("Content-Type"); ct != "" {
		headers["content-type"] = strings.TrimSpace(ct)
	}
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	var canonicalHeaders strings.Builder
	for _, name := range names {
		canonicalHeaders.WriteString(name + ":" + headers[name] + "\n")
	}
	signedHeaders := strings.Join(names, ";")
	scope := dateStamp + "/" + region + "/" + s3Service + "/" + s3Terminator
	canonicalRequest := strings.Join([]string{
		req.Method, canonicalURI(req.URL.Path), canonicalQueryFromURL(req.URL.RawQuery),
		canonicalHeaders.String(), signedHeaders, payloadHash,
	}, "\n")
	signer := &S3{secretKey: secretKey, region: region}
	sig := signer.signatureWithScope(amzDate, scope, canonicalRequest)
	req.Header.Set("Authorization", fmt.Sprintf("%s Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		s3Algorithm, accessKey, scope, signedHeaders, sig))
}

func (s *S3) signatureWithScope(amzDate, scope, canonicalRequest string) string {
	hashed := sha256Hex([]byte(canonicalRequest))
	stringToSign := s3Algorithm + "\n" + amzDate + "\n" + scope + "\n" + hashed
	dateStamp := strings.SplitN(scope, "/", 2)[0]
	kDate := hmacSHA256([]byte("AWS4"+s.secretKey), dateStamp)
	kRegion := hmacSHA256(kDate, s.region)
	kService := hmacSHA256(kRegion, s3Service)
	kSigning := hmacSHA256(kService, s3Terminator)
	return hex.EncodeToString(hmacSHA256(kSigning, stringToSign))
}

func (s *S3) canonicalPath(bucket, key string) string {
	if key == "" {
		return "/" + uriEncode(bucket, true)
	}
	return "/" + uriEncode(bucket, true) + "/" + uriEncode(key, false)
}

func (s *S3) host() string {
	u, err := url.Parse(s.endpoint)
	if err != nil {
		return strings.TrimPrefix(strings.TrimPrefix(s.endpoint, "http://"), "https://")
	}
	return u.Host
}

// canonicalURI re-encodes an already-built path the way SigV4 requires.
func canonicalURI(path string) string {
	segs := strings.Split(path, "/")
	for i, seg := range segs {
		segs[i] = uriEncode(seg, true)
	}
	return strings.Join(segs, "/")
}

func canonicalQueryString(values url.Values) string {
	type pair struct{ k, v string }
	pairs := make([]pair, 0, len(values))
	for k, vs := range values {
		ek := uriEncode(k, true)
		if len(vs) == 0 {
			pairs = append(pairs, pair{ek, ""})
			continue
		}
		for _, v := range vs {
			pairs = append(pairs, pair{ek, uriEncode(v, true)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].k == pairs[j].k {
			return pairs[i].v < pairs[j].v
		}
		return pairs[i].k < pairs[j].k
	})
	out := make([]string, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, p.k+"="+p.v)
	}
	return strings.Join(out, "&")
}

func canonicalQueryFromURL(raw string) string {
	if raw == "" {
		return ""
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return raw
	}
	return canonicalQueryString(values)
}

func uriEncode(s string, encodeSlash bool) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' || (c == '/' && !encodeSlash) {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hexDigits[c>>4])
		b.WriteByte(hexDigits[c&0x0f])
	}
	return b.String()
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}

func validBucket(bucket string) error {
	if bucket == "" || strings.ContainsAny(bucket, "/\\") || len(bucket) > 63 {
		return errors.New("oss: invalid bucket name")
	}
	return nil
}

func summarize(body []byte) string {
	if len(body) > 200 {
		body = body[:200]
	}
	return strings.TrimSpace(string(body))
}
