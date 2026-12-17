// Package validate holds configurable input validators shared by services.
// All thresholds come from configuration (auth.account_*, auth.password_*,
// user.nickname_max_len); no business limit is hardcoded here.
package validate

import (
	"errors"
	"regexp"
	"unicode"
	"unicode/utf8"

	"fim/pkg/errno"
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

// New compiles the account pattern; an empty pattern accepts any account
// matching the length bounds.
func New(rules Rules) (*Validator, error) {
	v := &Validator{rules: rules}
	if rules.AccountPattern != "" {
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
	n := utf8.RuneCountInString(account)
	if n < v.rules.AccountMin || (v.rules.AccountMax > 0 && n > v.rules.AccountMax) {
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
	if n < v.rules.PasswordMin || (v.rules.PasswordMax > 0 && n > v.rules.PasswordMax) {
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
	n := utf8.RuneCountInString(nickname)
	if n < v.rules.NicknameMin || (v.rules.NicknameMax > 0 && n > v.rules.NicknameMax) {
		return errno.New(errno.InvalidParam, "昵称长度不合法")
	}
	return nil
}

// ValidateText validates a non-empty text up to maxLen runes (msg.text_max_len).
func ValidateText(text string, maxLen int) error {
	n := utf8.RuneCountInString(text)
	if n == 0 || (maxLen > 0 && n > maxLen) {
		return errno.New(errno.InvalidParam, "消息内容不合法")
	}
	return nil
}

// ErrInvalidRules is returned when required rule fields are missing.
var ErrInvalidRules = errors.New("validate: invalid rules")
