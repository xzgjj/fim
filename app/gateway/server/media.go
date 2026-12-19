package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	filepb "fim/app/file/rpc/pb"
	"fim/pkg/errno"
)

// richMediaReq is the only client-controlled input accepted for msg_type 2..5.
// Every displayed field (name/size/mime/category) is rewritten from file
// metadata; unknown fields are rejected (spec4-2 V-01).
type richMediaReq struct {
	FileID       int64 `json:"fileId"`
	Duration     int64 `json:"duration"`
	Width        int   `json:"width"`
	Height       int   `json:"height"`
	PosterFileID int64 `json:"posterFileId"`
}

type richMediaOut struct {
	FileID       int64  `json:"fileId"`
	Name         string `json:"name"`
	Size         int64  `json:"size"`
	Mime         string `json:"mime"`
	Duration     int64  `json:"duration,omitempty"`
	Width        int    `json:"width,omitempty"`
	Height       int    `json:"height,omitempty"`
	PosterFileID int64  `json:"posterFileId,omitempty"`
}

// guardContent enforces the msgType allowlist and rewrites rich media content
// from trusted file metadata before it reaches conversation.
func (a *App) guardContent(ctx context.Context, senderID int64, msgType int32, content json.RawMessage) (json.RawMessage, error) {
	switch msgType {
	case 1:
		return content, nil
	case 2, 3, 4, 5:
		return a.guardRichMedia(ctx, senderID, msgType, content)
	case 6, 7, 8:
		return nil, errno.New(errno.InvalidParam, "客户端不允许发送该消息类型")
	default:
		return nil, errno.New(errno.InvalidParam, "消息类型无效")
	}
}

// categoryByType maps msgType to the required file category.
var categoryByType = map[int32]int32{2: 1, 3: 2, 4: 3, 5: 4}

func (a *App) guardRichMedia(ctx context.Context, senderID int64, msgType int32, content json.RawMessage) (json.RawMessage, error) {
	in, err := decodeRichReq(content)
	if err != nil {
		return nil, err
	}
	want, ok := categoryByType[msgType]
	if !ok {
		return nil, errno.New(errno.InvalidParam, "消息类型无效")
	}
	meta, err := a.requireOwnedFile(ctx, senderID, in.FileID, want)
	if err != nil {
		return nil, err
	}
	out, err := a.buildRichOut(ctx, senderID, msgType, meta, in)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, errno.New(errno.InternalError, "")
	}
	return raw, nil
}

func decodeRichReq(content json.RawMessage) (richMediaReq, error) {
	var in richMediaReq
	if len(content) == 0 {
		return in, errno.New(errno.InvalidParam, "消息内容不是合法 JSON")
	}
	if err := decodeStrictJSON(content, &in); err != nil {
		return in, errno.New(errno.InvalidParam, "富媒体内容无效")
	}
	if in.FileID <= 0 {
		return in, errno.New(errno.InvalidParam, "缺少 fileId")
	}
	if in.Duration < 0 || in.Width < 0 || in.Height < 0 || in.PosterFileID < 0 {
		return in, errno.New(errno.InvalidParam, "富媒体字段无效")
	}
	return in, nil
}

func (a *App) buildRichOut(ctx context.Context, senderID int64, msgType int32, meta *filepb.FileMeta, in richMediaReq) (richMediaOut, error) {
	out := richMediaOut{FileID: meta.ID, Name: meta.Name, Size: meta.Size, Mime: meta.Mime}
	switch msgType {
	case 2:
		return buildImageOut(out, in)
	case 3:
		return buildFileOut(out, in)
	case 4:
		return buildVoiceOut(out, in, a.cfg.Voice.MaxDuration)
	default:
		return a.buildVideoOut(ctx, senderID, out, in)
	}
}

func buildImageOut(out richMediaOut, in richMediaReq) (richMediaOut, error) {
	if in.Duration != 0 || in.PosterFileID != 0 {
		return out, errno.New(errno.InvalidParam, "图片内容字段无效")
	}
	out.Width, out.Height = in.Width, in.Height
	return out, nil
}

func buildFileOut(out richMediaOut, in richMediaReq) (richMediaOut, error) {
	if in.Duration != 0 || in.Width != 0 || in.Height != 0 || in.PosterFileID != 0 {
		return out, errno.New(errno.InvalidParam, "文件内容字段无效")
	}
	return out, nil
}

func buildVoiceOut(out richMediaOut, in richMediaReq, maxDuration int) (richMediaOut, error) {
	if in.Duration <= 0 || in.Width != 0 || in.Height != 0 || in.PosterFileID != 0 {
		return out, errno.New(errno.InvalidParam, "语音内容字段无效")
	}
	if maxDuration > 0 && in.Duration > int64(maxDuration) {
		return out, errno.New(errno.InvalidParam, "语音时长超出限制")
	}
	out.Duration = in.Duration
	return out, nil
}

func (a *App) buildVideoOut(ctx context.Context, senderID int64, out richMediaOut, in richMediaReq) (richMediaOut, error) {
	out.Duration, out.Width, out.Height = in.Duration, in.Width, in.Height
	if in.PosterFileID <= 0 {
		return out, nil
	}
	if _, err := a.requireOwnedFile(ctx, senderID, in.PosterFileID, 1); err != nil {
		if errno.Is(err, errno.FileNotFound) {
			return out, errno.New(errno.InvalidParam, "视频封面无效")
		}
		return out, err
	}
	out.PosterFileID = in.PosterFileID
	return out, nil
}

// requireOwnedFile checks existence, status=0, uploader ownership and category.
func (a *App) requireOwnedFile(ctx context.Context, senderID, fileID int64, wantCategory int32) (*filepb.FileMeta, error) {
	if a.file == nil {
		return nil, errno.New(errno.InternalError, "文件服务未接入")
	}
	resp, err := a.file.GetFileMeta(ctx, &filepb.GetFileMetaReq{FileID: fileID})
	if err != nil {
		if errno.Is(err, errno.FileNotFound) {
			return nil, errno.New(errno.FileNotFound, "")
		}
		return nil, err
	}
	if resp == nil || resp.Meta == nil || resp.Meta.Status != 0 || resp.Meta.UploaderID != senderID {
		return nil, errno.New(errno.FileNotFound, "")
	}
	if resp.Meta.Category != wantCategory {
		return nil, errno.New(errno.InvalidParam, "文件类型与消息类型不匹配")
	}
	return resp.Meta, nil
}

// decodeStrictJSON rejects unknown fields and trailing data.
func decodeStrictJSON(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("trailing data")
	}
	return nil
}
