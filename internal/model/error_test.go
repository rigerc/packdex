package model

import (
	"errors"
	"slices"
	"testing"
)

func TestJoinErrors(t *testing.T) {
	t.Parallel()
	one := &Error{Code: CodeNotFound, Message: "no a", Hint: "", Entries: nil, Err: nil}
	two := errors.New("no b")
	if err := JoinErrors([]error{nil, nil}, "x", ""); err != nil {
		t.Errorf("no errors: %v", err)
	}
	if err := JoinErrors([]error{nil, one}, "x", ""); !errors.Is(err, one) {
		t.Errorf("one error: %v", err)
	}
	var got *Error
	err := JoinErrors([]error{one, nil, two}, "went wrong", "hint")
	if !errors.As(err, &got) || got.Code != CodeNotFound || got.Message != "2 went wrong" || got.Hint != "hint" ||
		!slices.Equal(got.Entries, []string{"no a", "no b"}) {
		t.Errorf("two errors: %+v", err)
	}
}
