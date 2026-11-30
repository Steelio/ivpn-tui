package instance

import (
	"errors"
	"testing"
)

func TestSingleInstance(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	if Running("x") {
		t.Fatal("nothing should be running yet")
	}
	release, err := Acquire("x")
	if err != nil {
		t.Fatal(err)
	}
	if !Running("x") {
		t.Fatal("lock not visible")
	}
	if _, err := Acquire("x"); !errors.Is(err, ErrRunning) {
		t.Fatalf("second acquire: %v", err)
	}
	if Running("y") {
		t.Fatal("roles must be independent")
	}
	release()
	if Running("x") {
		t.Fatal("release did not free the lock")
	}
}
