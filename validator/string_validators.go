package validator

import (
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
)

type minLengthValidator struct {
	min int
}

func (v *minLengthValidator) Name() string {
	return "min_length"
}

func (v *minLengthValidator) Validate(str string) error {
	if len(str) < v.min {
		return fmt.Errorf("%w %d", ErrLengthMin, v.min)
	}
	return nil
}

func MinLength(min int) Validator[string] {
	return &minLengthValidator{min: min}
}

type maxLengthValidator struct {
	max int
}

func (v *maxLengthValidator) Name() string {
	return "max_length"
}

func (v *maxLengthValidator) Validate(str string) error {
	if len(str) > v.max {
		return fmt.Errorf("%w %d", ErrLengthMax, v.max)
	}
	return nil
}

func MaxLength(max int) Validator[string] {
	return &maxLengthValidator{max: max}
}

type emailValidator struct{}

func (v *emailValidator) Name() string {
	return "email"
}

func (v *emailValidator) Validate(str string) error {
	_, err := mail.ParseAddress(str)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNotValidEmail, err)
	}
	return nil
}

func Email() Validator[string] {
	return &emailValidator{}
}

type urlValidator struct{}

func (v *urlValidator) Name() string {
	return "url"
}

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

func URL() Validator[string] {
	return &urlValidator{}
}

var uuidRegex = regexp.MustCompile("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")

type uuidValidator struct{}

func (v *uuidValidator) Name() string {
	return "uuid"
}

func (v *uuidValidator) Validate(str string) error {
	s := strings.TrimSpace(str)
	if len(s) == 36 && uuidRegex.MatchString(s) {
		return nil
	}
	if len(s) == 32 {
		for _, r := range s {
			if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
				return ErrNotValidUUID
			}
		}
		return nil
	}
	return ErrNotValidUUID
}

func UUID() Validator[string] {
	return &uuidValidator{}
}
