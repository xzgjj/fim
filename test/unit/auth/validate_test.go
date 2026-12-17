package auth_test

import (
	"strings"
	"testing"

	"fim/pkg/errno"
	"fim/pkg/validate"
)

func testValidator(t *testing.T) *validate.Validator {
	t.Helper()
	v, err := validate.New(validate.Rules{
		AccountPattern:        `^[a-zA-Z][a-zA-Z0-9_]{2,15}$`,
		AccountMin:            3,
		AccountMax:            16,
		PasswordMin:           8,
		PasswordMax:           32,
		PasswordRequireLetter: true,
		PasswordRequireDigit:  true,
		NicknameMin:           1,
		NicknameMax:           5,
	})
	if err != nil {
		t.Fatalf("new validator: %v", err)
	}
	return v
}

func TestAccountValidation(t *testing.T) {
	v := testValidator(t)
	valid := []string{"abc", "user_01", "A12345"}
	for _, s := range valid {
		if err := v.Account(s); err != nil {
			t.Fatalf("account %q rejected: %v", s, err)
		}
	}
	invalid := []string{"", "ab", "1abc", "has space", "toolongaccountname", "中文名"}
	for _, s := range invalid {
		if err := v.Account(s); errno.CodeOf(err) != errno.InvalidParam {
			t.Fatalf("account %q code=%d want 10001", s, errno.CodeOf(err))
		}
	}
}

func TestPasswordValidation(t *testing.T) {
	v := testValidator(t)
	if err := v.Password("abc12345"); err != nil {
		t.Fatalf("valid password rejected: %v", err)
	}
	cases := []string{"short1a", "abcdefgh", "12345678", strings.Repeat("a1", 17)}
	for _, s := range cases {
		if err := v.Password(s); errno.CodeOf(err) != errno.InvalidParam {
			t.Fatalf("password %q code=%d want 10001", s, errno.CodeOf(err))
		}
	}
}

func TestNicknameValidation(t *testing.T) {
	v := testValidator(t)
	if err := v.Nickname("枫枫"); err != nil {
		t.Fatalf("valid nickname rejected: %v", err)
	}
	for _, s := range []string{"", "六个字的昵称啊"} {
		if err := v.Nickname(s); errno.CodeOf(err) != errno.InvalidParam {
			t.Fatalf("nickname %q code=%d want 10001", s, errno.CodeOf(err))
		}
	}
}

func TestValidateTextAndPatternErrors(t *testing.T) {
	if err := validate.ValidateText("你好", 2); err != nil {
		t.Fatalf("valid text rejected: %v", err)
	}
	if err := validate.ValidateText("", 10); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("empty text code=%d", errno.CodeOf(err))
	}
	if err := validate.ValidateText("三个字", 2); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("oversize text code=%d", errno.CodeOf(err))
	}
	if _, err := validate.New(validate.Rules{AccountPattern: "["}); err == nil {
		t.Fatal("invalid regexp should fail")
	}
	v, err := validate.New(validate.Rules{AccountMin: 1, AccountMax: 4})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Account("abcd"); err != nil {
		t.Fatalf("empty pattern should accept by length: %v", err)
	}
	var nilValidator *validate.Validator
	if err := nilValidator.Account("abc"); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("nil validator code=%d", errno.CodeOf(err))
	}
	if err := nilValidator.Password("x"); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("nil validator password code=%d", errno.CodeOf(err))
	}
	if err := nilValidator.Nickname("x"); errno.CodeOf(err) != errno.InvalidParam {
		t.Fatalf("nil validator nickname code=%d", errno.CodeOf(err))
	}
	if err := validate.ErrInvalidRules; err == nil {
		t.Fatal("sentinel error missing")
	}
}
