package validator

// BeTrue requires a bool value to be true.
func BeTrue() Validator[bool] {
	return &beTrueValidator{}
}

// BeFalse requires a bool value to be false.
func BeFalse() Validator[bool] {
	return &beFalseValidator{}
}

// Unexported implementations.

// beTrueValidator implements BeTrue.
type beTrueValidator struct{}

// Name reports the rule identifier.
func (v *beTrueValidator) Name() string { return "be_true" }

// Validate fails with ErrMustBeTrue when b is false.
func (v *beTrueValidator) Validate(b bool) error {
	if !b {
		return ErrMustBeTrue
	}
	return nil
}

// beFalseValidator implements BeFalse.
type beFalseValidator struct{}

// Name reports the rule identifier.
func (v *beFalseValidator) Name() string { return "be_false" }

// Validate fails with ErrMustBeFalse when b is true.
func (v *beFalseValidator) Validate(b bool) error {
	if b {
		return ErrMustBeFalse
	}
	return nil
}
