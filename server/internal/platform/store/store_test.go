package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type record struct {
	Value string `json:"value"`
}

func TestUpdateRollsBackHandlerAndDiskFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, record{Value: "before"})
	if err != nil {
		t.Fatal(err)
	}
	err = s.Update(func(r *record) error { r.Value = "bad"; return errors.New("rejected") })
	if err == nil {
		t.Fatal("handler error lost")
	}
	s.View(func(r record) error {
		if r.Value != "before" {
			t.Fatal("handler error mutated state")
		}
		return nil
	})
	if err = os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	err = s.Update(func(r *record) error { r.Value = "not durable"; return nil })
	if err == nil {
		t.Fatal("write failure hidden")
	}
	s.View(func(r record) error {
		if r.Value != "before" {
			t.Fatal("failed disk commit changed state")
		}
		return nil
	})
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = s.Update(func(r *record) error { r.Value = "committed"; return nil }); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path, record{})
	if err != nil {
		t.Fatal(err)
	}
	reopened.View(func(r record) error {
		if r.Value != "committed" {
			t.Fatal("committed state not durable")
		}
		return nil
	})
}
