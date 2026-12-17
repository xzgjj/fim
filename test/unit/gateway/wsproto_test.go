package gateway_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"fim/pkg/errno"
	"fim/pkg/wsproto"
)

func TestWSSProtoEncodeDecodeRoundTrip(t *testing.T) {
	raw, err := wsproto.Encode(wsproto.CmdPing, "req-1", map[string]int64{"ts": 123})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	got, err := wsproto.Decode(raw, 4096)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Cmd != wsproto.CmdPing || got.ReqID != "req-1" || got.TS <= 0 {
		t.Fatalf("unexpected frame: %+v", got)
	}
	var data map[string]int64
	if err := json.Unmarshal(got.Data, &data); err != nil || data["ts"] != 123 {
		t.Fatalf("data=%s err=%v", got.Data, err)
	}
}

func TestWSProtoEncodeWithSIDAndNilData(t *testing.T) {
	raw, err := wsproto.EncodeWithSID(wsproto.CmdPong, 7, nil)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	got, err := wsproto.Decode(raw, 4096)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.SID != 7 || len(got.Data) != 0 {
		t.Fatalf("unexpected frame: %+v", got)
	}
}

func TestWSProtoDecodeLimits(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
		max  int
		want errno.Code
	}{
		{"oversize raw", []byte(strings.Repeat("a", 100)), 10, errno.PayloadTooLarge},
		{"oversize data field", []byte(`{"cmd":"ping","data":"1234567890"}`), 8, errno.PayloadTooLarge},
		{"invalid json", []byte(`{not-json`), 4096, errno.InvalidParam},
		{"empty cmd", []byte(`{"ts":1}`), 4096, errno.InvalidParam},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := wsproto.Decode(c.raw, c.max); errno.CodeOf(err) != c.want {
				t.Fatalf("code=%d want=%d err=%v", errno.CodeOf(err), c.want, err)
			}
		})
	}
}

func TestWSProtoErrorFrameAndKnownCmds(t *testing.T) {
	raw := wsproto.ErrorFrame("req-9", errno.RateLimited, "")
	got, err := wsproto.Decode(raw, 4096)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Cmd != wsproto.CmdError || got.ReqID != "req-9" {
		t.Fatalf("unexpected error frame: %+v", got)
	}
	var data wsproto.ErrorData
	if err := json.Unmarshal(got.Data, &data); err != nil {
		t.Fatalf("error data: %v", err)
	}
	if data.Code != int(errno.RateLimited) || data.Message == "" || data.ReqID != "req-9" {
		t.Fatalf("unexpected error data: %+v", data)
	}
	for _, cmd := range []string{wsproto.CmdPing, wsproto.CmdMsgSend, wsproto.CmdCallHangup} {
		if !wsproto.IsKnownCmd(cmd) {
			t.Fatalf("cmd %q should be registered", cmd)
		}
	}
	if wsproto.IsKnownCmd("no.such.cmd") {
		t.Fatal("unknown cmd reported as registered")
	}
	if _, err := wsproto.Encode(wsproto.CmdPing, "", make(chan int)); err == nil {
		t.Fatal("unmarshalable data should fail")
	}
}

func TestWSProtoValidate(t *testing.T) {
	if err := (&wsproto.Frame{Cmd: ""}).Validate(10); !errors.Is(err, errno.New(errno.InvalidParam, "")) {
		t.Fatalf("empty cmd should be invalid param, got %v", err)
	}
	if err := (&wsproto.Frame{Cmd: "ping", Data: json.RawMessage(`"123456"`)}).Validate(4); errno.CodeOf(err) != errno.PayloadTooLarge {
		t.Fatalf("oversize data should be 10002, got %v", err)
	}
	if err := (&wsproto.Frame{Cmd: "ping"}).Validate(0); err != nil {
		t.Fatalf("valid frame rejected: %v", err)
	}
	if wsproto.MustEncode(wsproto.CmdPong, "r", map[string]int64{"ts": 1}) == nil || time.Now().UnixMilli() == 0 {
		t.Fatal("must encode returned nil")
	}
}

func TestMustEncodePanicsOnBadPayload(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("MustEncode should panic on unmarshalable payload")
		}
	}()
	wsproto.MustEncode(wsproto.CmdPong, "r", make(chan int))
}
