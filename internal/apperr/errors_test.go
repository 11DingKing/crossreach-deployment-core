package apperr

import (
	"errors"
	"fmt"
	"testing"
)

func TestNewAndWrapExposeStableCodeAndMessage(t *testing.T) {
	plain := New(CodeInvalid, "input is invalid")
	if CodeOf(plain) != CodeInvalid || MessageOf(plain) != "input is invalid" {
		t.Fatalf("plain error metadata = %s %q", CodeOf(plain), MessageOf(plain))
	}
	root := errors.New("connection reset")
	wrapped := Wrap(CodeUnavailable, "database unavailable", root)
	if CodeOf(wrapped) != CodeUnavailable || MessageOf(wrapped) != "database unavailable" {
		t.Fatalf("wrapped metadata = %s %q", CodeOf(wrapped), MessageOf(wrapped))
	}
	if !errors.Is(wrapped, root) {
		t.Fatal("Wrap() did not retain root error")
	}
	if got := wrapped.Error(); got != "database unavailable: connection reset" {
		t.Fatalf("wrapped Error() = %q", got)
	}
}

func TestNestedWrappingPreservesApplicationClassification(t *testing.T) {
	root := errors.New("constraint")
	application := Wrap(CodeConflict, "resource changed", root)
	nested := fmt.Errorf("service operation: %w", application)
	if CodeOf(nested) != CodeConflict {
		t.Fatalf("CodeOf(nested) = %s", CodeOf(nested))
	}
	if MessageOf(nested) != "resource changed" {
		t.Fatalf("MessageOf(nested) = %q", MessageOf(nested))
	}
	if !IsCode(nested, CodeConflict) || IsCode(nested, CodeInternal) {
		t.Fatalf("IsCode() classification incorrect")
	}
}

func TestUnknownErrorsMapToInternalWithoutLeakingDetails(t *testing.T) {
	err := errors.New("secret driver diagnostics")
	if CodeOf(err) != CodeInternal {
		t.Fatalf("CodeOf(unknown) = %s", CodeOf(err))
	}
	if MessageOf(err) != "internal service failure" {
		t.Fatalf("MessageOf(unknown) = %q", MessageOf(err))
	}
	if !IsCode(err, CodeInternal) {
		t.Fatal("unknown error must classify as internal")
	}
}

func TestWrapNilDoesNotInventAnError(t *testing.T) {
	if got := Wrap(CodeInternal, "should not exist", nil); got != nil {
		t.Fatalf("Wrap(nil) = %v, want nil", got)
	}
}

func TestErrorWithoutCauseUsesOnlyPublicMessage(t *testing.T) {
	err := &Error{Code: CodeForbidden, Message: "access denied"}
	if got := err.Error(); got != "access denied" {
		t.Fatalf("Error() = %q", got)
	}
	if err.Unwrap() != nil {
		t.Fatalf("Unwrap() = %v, want nil", err.Unwrap())
	}
}
