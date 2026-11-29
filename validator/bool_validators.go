package validator

type beTrueValidator struct{}

func (v *beTrueValidator) Name() string { return "be_true" }
func (v *beTrueValidator) Validate(b bool) error {
	if !b {
		return ErrMustBeTrue
	}
	return nil
}

func BeTrue() Validator[bool] {
	return &beTrueValidator{}
}

type beFalseValidator struct{}

func (v *beFalseValidator) Name() string { return "be_false" }
func (v *beFalseValidator) Validate(b bool) error {
	if b {
		return ErrMustBeFalse
	}
	return nil
}

func BeFalse() Validator[bool] {
	return &beFalseValidator{}
}
