package gateway_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"fim/pkg/errno"
)

func TestFromErrorNormalizesUnknown(t *testing.T) {
	cases := []struct {
		name string
		in   error
		want errno.Code
	}{
		{"nil", nil, errno.OK},
		{"biz passthrough", errno.New(errno.RecallExpired, "超过撤回窗口"), errno.RecallExpired},
		{"wrapped biz passthrough", fmt.Errorf("layer: %w", errno.New(errno.Unauthorized, "")), errno.Unauthorized},
		{"unknown driver error", errors.New("sql: connection refused"), errno.InternalError},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := errno.FromError(c.in).Code; got != c.want {
				t.Fatalf("code=%d want=%d", got, c.want)
			}
		})
	}
}

func TestFromErrorDoesNotLeakCause(t *testing.T) {
	got := errno.FromError(errors.New("sql: user password=secret"))
	if strings.Contains(got.Msg, "sql") || strings.Contains(got.Msg, "secret") {
		t.Fatalf("unknown error leaked details: %q", got.Msg)
	}
	if got.Msg != errno.DefaultMessage(errno.InternalError) {
		t.Fatalf("message=%q want default internal error message", got.Msg)
	}
}

func TestAllCodesRegisteredAndRoundTrip(t *testing.T) {
	all := errno.All()
	if len(all) != 41 {
		t.Fatalf("registered codes=%d want 41 (must register the full table once)", len(all))
	}
	seen := map[errno.Code]bool{}
	for _, meta := range all {
		if seen[meta.Code] {
			t.Fatalf("duplicate code %d", meta.Code)
		}
		seen[meta.Code] = true
		e := errno.New(meta.Code, "")
		if e.Code != meta.Code || e.Msg != meta.Message || e.Error() != meta.Message {
			t.Fatalf("code %d metadata mismatch: %+v", meta.Code, e)
		}
		got := errno.FromError(e)
		if got.Code != meta.Code || got.Msg != meta.Message {
			t.Fatalf("FromError(code %d) = %+v", meta.Code, got)
		}
		if !errno.Is(e, meta.Code) || errno.CodeOf(e) != meta.Code {
			t.Fatalf("Is/CodeOf mismatch for %d", meta.Code)
		}
		looked, ok := errno.Lookup(meta.Code)
		if !ok || looked != meta {
			t.Fatalf("Lookup(%d) = %+v, %v", meta.Code, looked, ok)
		}
	}
}

func TestNewCustomMessageAndUnknownLookup(t *testing.T) {
	e := errno.New(errno.AccountExists, "账号已存在")
	if e.Msg != "账号已存在" {
		t.Fatalf("custom message lost: %+v", e)
	}
	if _, ok := errno.Lookup(errno.Code(99999)); ok {
		t.Fatal("unknown code should not be registered")
	}
	if msg := errno.DefaultMessage(errno.Code(99999)); msg != errno.DefaultMessage(errno.InternalError) {
		t.Fatalf("unknown code message=%q", msg)
	}
	if e := errno.New(errno.Code(99999), ""); e.Code != errno.Code(99999) || e.Msg == "" {
		t.Fatalf("unknown custom code should still carry a message: %+v", e)
	}
	var nilErr *errno.Error
	if nilErr.Error() != "" {
		t.Fatal("nil error should format empty")
	}
}

func TestDefaultMessageUnknownCode(t *testing.T) {
	if got := errno.DefaultMessage(errno.Code(99999)); got == "" {
		t.Fatal("unknown code should still yield a non-empty default message")
	}
}

func TestErrorCodes50003And20003(t *testing.T) {
	if errno.GroupDisbanded != 50003 {
		t.Fatalf("GroupDisbanded=%d want 50003", errno.GroupDisbanded)
	}
	if errno.Forbidden != 20003 {
		t.Fatalf("Forbidden=%d want 20003", errno.Forbidden)
	}
	meta, ok := errno.Lookup(errno.GroupDisbanded)
	if !ok || meta.Name != "GroupDisbanded" || meta.Message == "" {
		t.Fatalf("50003 metadata=%+v ok=%v", meta, ok)
	}
	meta, ok = errno.Lookup(errno.Forbidden)
	if !ok || meta.Name != "Forbidden" || meta.Message == "" {
		t.Fatalf("20003 metadata=%+v ok=%v", meta, ok)
	}
	forbidden := errno.New(errno.Forbidden, "")
	if errno.CodeOf(fmt.Errorf("gateway: %w", forbidden)) != errno.Forbidden {
		t.Fatalf("wrapped 20003 not preserved")
	}
}
