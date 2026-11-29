package web

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kcmvp/goat/testdata/models"
)

func TestValidateRequest_Success(t *testing.T) {
	vo, err := ValidateRequest[models.Product]("", map[string]string{
		"id": "x", "name": "n", "price": "1.5", "stock": "3",
	})
	if err != nil {
		t.Fatalf("unexpected error %v", err)
	}
	if got := vo.MustString("id"); got != "x" {
		t.Fatalf("id = %q, want x", got)
	}
	if got := vo.MustFloat64("price"); got != 1.5 {
		t.Fatalf("price = %v, want 1.5", got)
	}
	if got := vo.MustInt("stock"); got != 3 {
		t.Fatalf("stock = %d, want 3", got)
	}
}

func TestValidateRequest_MissingRequiredIsValidationError(t *testing.T) {
	_, err := ValidateRequest[models.Product](`{"id":"x"}`, nil)
	if err == nil {
		t.Fatalf("expected an error")
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error type = %T, want *ValidationError", err)
	}
	if _, ok := ve.Fields["name"]; !ok {
		t.Fatalf("fields = %v, want name (required)", ve.Fields)
	}
}

func TestValidateRequest_MalformedJSONIsValidationError(t *testing.T) {
	_, err := ValidateRequest[models.Product](`{"id":`, nil)
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error type = %T, want *ValidationError", err)
	}
	if _, ok := ve.Fields[bodyErrorKey]; !ok {
		t.Fatalf("fields = %v, want body key %q", ve.Fields, bodyErrorKey)
	}
}

// TestWebPackageIsFrameworkAgnostic locks the "no HTTP framework" rule (Task 4B.2 TR)
// by scanning every source file of the web package for framework imports.
func TestWebPackageIsFrameworkAgnostic(t *testing.T) {
	const self = "validate_request_test.go" // holds the forbidden literals, so skip it
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no go source files found in web package")
	}
	for _, f := range files {
		if filepath.Base(f) == self {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		if strings.Contains(src, `"net/http"`) {
			t.Errorf("%s imports net/http; web must stay framework-agnostic", f)
		}
		if strings.Contains(src, "gin-gonic") {
			t.Errorf("%s imports gin; web must stay framework-agnostic", f)
		}
	}
}
