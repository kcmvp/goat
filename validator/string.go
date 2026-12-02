package validator

import (
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
)

// MinLength requires a string to be at least min bytes long.
func MinLength(min int) Validator[string] {
	return &minLengthValidator{min: min}
}

// MaxLength requires a string to be at most max bytes long.
func MaxLength(max int) Validator[string] {
	return &maxLengthValidator{max: max}
}

// Email requires a string to be a parseable RFC 5322 email address.
func Email() Validator[string] {
	return &emailValidator{}
}

// URL requires a string to be a parseable URL carrying both a scheme and a host.
func URL() Validator[string] {
	return &urlValidator{}
}

// UUID requires a string to be a UUID, in either canonical 36-character or
// compact 32-hex-character form.
func UUID() Validator[string] {
	return &uuidValidator{}
}

// Unexported implementations.

// uuidRegex matches a canonical 36-character UUID.
var uuidRegex = regexp.MustCompile("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")

// minLengthValidator implements MinLength.
type minLengthValidator struct {
	min int
}

// Name reports the rule identifier.
func (v *minLengthValidator) Name() string {
	return "min_length"
}

// Validate fails with ErrLengthMin when str is shorter than the minimum.
func (v *minLengthValidator) Validate(str string) error {
	if len(str) < v.min {
		return fmt.Errorf("%w %d", ErrLengthMin, v.min)
	}
	return nil
}

// maxLengthValidator implements MaxLength.
type maxLengthValidator struct {
	max int
}

// Name reports the rule identifier.
func (v *maxLengthValidator) Name() string {
	return "max_length"
}

// Validate fails with ErrLengthMax when str is longer than the maximum.
func (v *maxLengthValidator) Validate(str string) error {
	if len(str) > v.max {
		return fmt.Errorf("%w %d", ErrLengthMax, v.max)
	}
	return nil
}

// emailValidator implements Email.
type emailValidator struct{}

// Name reports the rule identifier.
func (v *emailValidator) Name() string {
	return "email"
}

// Validate fails with ErrNotValidEmail when str is not a valid address.
func (v *emailValidator) Validate(str string) error {
	_, err := mail.ParseAddress(str)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNotValidEmail, err)
	}
	return nil
}

// urlValidator implements URL.
type urlValidator struct{}

// Name reports the rule identifier.
func (v *urlValidator) Name() string {
	return "url"
}

// Validate fails with ErrNotValidURL when str lacks a scheme or a host.
func (v *urlValidator) Validate(str string) error {
	u, err := url.Parse(str)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNotValidURL, err)
	}
	if u.Scheme == "" || u.Host == "" {
		return ErrNotValidURL
	}
	return nil
}

// uuidValidator implements UUID.
type uuidValidator struct{}

// Name reports the rule identifier.
func (v *uuidValidator) Name() string {
	return "uuid"
}

// Validate accepts a canonical 36-character UUID or a 32-character hex string.
func (v *uuidValidator) Validate(str string) error {
	s := strings.TrimSpace(str)
	if len(s) == 36 && uuidRegex.MatchString(s) {
		return nil
	}
	if len(s) == 32 {
		for _, r := range s {
			if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
				return ErrNotValidUUID
			}
		}
		return nil
	}
	return ErrNotValidUUID
}
