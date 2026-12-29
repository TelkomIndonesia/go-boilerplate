package codex

import (
	"io"
	"iter"
	"strings"
	"sync"
	"testing"
)

type repeatableField string

func (f repeatableField) Key() string               { return string(f) }
func (f repeatableField) Meta() map[string][]string { return nil }
func (f repeatableField) Value() io.Reader         { return strings.NewReader(string(f)) }

func TestExternalFieldsRepeatableAndConcurrent(t *testing.T) {
	fields := ExternalFielder[struct{}]{
		partsRef: map[string]struct{}{"a": {}, "b": {}},
		partsIter: iter.Seq2[ExternalField, error](func(yield func(ExternalField, error) bool) {
			for _, key := range []repeatableField{"a", "a", "b", "unreferenced"} {
				if !yield(key, nil) {
					return
				}
			}
		}),
	}
	seq := fields.ExternalFields()
	check := func() {
		var keys []string
		for field, err := range seq {
			if err != nil {
				t.Errorf("unexpected error: %v", err)
				return
			}
			keys = append(keys, field.Key())
		}
		if len(keys) != 2 || keys[0] != "a" || keys[1] != "b" {
			t.Errorf("got keys %v, want [a b]", keys)
		}
	}
	check()
	check()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				check()
			}
		}()
	}
	wg.Wait()
}
