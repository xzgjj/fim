// Package validate holds configurable input validators shared by services.
// Thresholds come from configuration (auth.account_*, auth.password_*,
// user.nickname_max_len); package hard caps below bound any missing or
// inflated configured maximum.
package validate

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"fim/pkg/errno"
)

// Hard caps applied when configuration omits or inflates a maximum. They
// prevent a missing/zero max from silently disabling length limits (PKG-004).
const (
	MaxAccountLen  = 64
	MaxPasswordLen = 128
	MaxNicknameLen = 128
	MaxPatternLen  = 256
	MaxTextRunes   = 65536
)

// Rules configures the validator thresholds.
type Rules struct {
	AccountPattern        string `json:"accountPattern"`
	AccountMin            int    `json:"accountMin"`
	AccountMax            int    `json:"accountMax"`
	PasswordMin           int    `json:"passwordMin"`
	PasswordMax           int    `json:"passwordMax"`
	PasswordRequireLetter bool   `json:"passwordRequireLetter"`
	PasswordRequireDigit  bool   `json:"passwordRequireDigit"`
	NicknameMin           int    `json:"nicknameMin"`
	NicknameMax           int    `json:"nicknameMax"`
}

// Validator validates auth inputs against Rules.
type Validator struct {
	rules     Rules
	accountRE *regexp.Regexp
}

// New compiles the account pattern and validates/normalizes the length
// ranges. An empty pattern accepts any account matching the length bounds.
// A non-positive maximum falls back to the package hard cap instead of
// disabling the limit; an inverted or out-of-range interval is an error.
func New(rules Rules) (*Validator, error) {
	if len(rules.AccountPattern) > MaxPatternLen {
		return nil, fmt.Errorf("%w: accountPattern exceeds %d bytes", ErrInvalidRules, MaxPatternLen)
	}
	normalize := func(name string, min, max, hardCap int) (int, int, error) {
		if min < 0 {
			return 0, 0, fmt.Errorf("%w: %s min must be >= 0", ErrInvalidRules, name)
		}
		if max <= 0 || max > hardCap {
			max = hardCap
		}
		if min > max {
			return 0, 0, fmt.Errorf("%w: %s min %d exceeds max %d", ErrInvalidRules, name, min, max)
		}
		return min, max, nil
	}
	var err error
	if rules.AccountMin, rules.AccountMax, err = normalize("account", rules.AccountMin, rules.AccountMax, MaxAccountLen); err != nil {
		return nil, err
	}
	if rules.PasswordMin, rules.PasswordMax, err = normalize("password", rules.PasswordMin, rules.PasswordMax, MaxPasswordLen); err != nil {
		return nil, err
	}
	if rules.NicknameMin, rules.NicknameMax, err = normalize("nickname", rules.NicknameMin, rules.NicknameMax, MaxNicknameLen); err != nil {
		return nil, err
	}
	v := &Validator{rules: rules}
	if rules.AccountPattern != "" {
		// Go's regexp is RE2: matching is linear in input length and has no
		// catastrophic backtracking; the length cap above bounds compile cost.
		re, err := regexp.Compile(rules.AccountPattern)
		if err != nil {
			return nil, err
		}
		v.accountRE = re
	}
	return v, nil
}

// Account validates account format and length.
func (v *Validator) Account(account string) error {
	if v == nil {
		return errno.New(errno.InvalidParam, "参数错误")
	}
	account = strings.TrimSpace(account)
	n := utf8.RuneCountInString(account)
	if n < v.rules.AccountMin || n > v.rules.AccountMax {
		return errno.New(errno.InvalidParam, "账号格式不正确")
	}
	if v.accountRE != nil && !v.accountRE.MatchString(account) {
		return errno.New(errno.InvalidParam, "账号格式不正确")
	}
	return nil
}

// Password validates password length and optional character-class requirements.
func (v *Validator) Password(password string) error {
	if v == nil {
		return errno.New(errno.InvalidParam, "参数错误")
	}
	n := utf8.RuneCountInString(password)
	if n < v.rules.PasswordMin || n > v.rules.PasswordMax {
		return errno.New(errno.InvalidParam, "密码强度不符合要求")
	}
	var hasLetter, hasDigit bool
	for _, r := range password {
		if unicode.IsLetter(r) {
			hasLetter = true
		}
		if unicode.IsDigit(r) {
			hasDigit = true
		}
	}
	if v.rules.PasswordRequireLetter && !hasLetter {
		return errno.New(errno.InvalidParam, "密码必须包含字母")
	}
	if v.rules.PasswordRequireDigit && !hasDigit {
		return errno.New(errno.InvalidParam, "密码必须包含数字")
	}
	return nil
}

// Nickname validates nickname length bounds.
func (v *Validator) Nickname(nickname string) error {
	if v == nil {
		return errno.New(errno.InvalidParam, "参数错误")
	}
	nickname = strings.TrimSpace(nickname)
	n := utf8.RuneCountInString(nickname)
	if n < v.rules.NicknameMin || n > v.rules.NicknameMax {
		return errno.New(errno.InvalidParam, "昵称长度不合法")
	}
	return nil
}

// ValidateText validates a non-empty text up to maxLen runes (msg.text_max_len).
func ValidateText(text string, maxLen int) error {
	if maxLen <= 0 || maxLen > MaxTextRunes {
		maxLen = MaxTextRunes
	}
	n := utf8.RuneCountInString(text)
	if n == 0 || n > maxLen {
		return errno.New(errno.InvalidParam, "消息内容不合法")
	}
	return nil
}

// ErrInvalidRules is returned when required rule fields are missing.
var ErrInvalidRules = errors.New("validate: invalid rules")
