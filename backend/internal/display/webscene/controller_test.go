package webscene

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDecodeOptionsRejectsUnknownAndTrailingValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "unknown", raw: `{"unknown":true}`, want: "unknown field"},
		{name: "trailing", raw: `{} {}`, want: "multiple JSON values"},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := decodeOptions(json.RawMessage(test.raw))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("decodeOptions(%q) error = %v, want %q", test.raw, err, test.want)
			}
		})
	}
}

func TestJSStringEscapesExecutableInput(t *testing.T) {
	t.Parallel()

	got := jsString(`x"); throw new Error("boom`)
	if got != `"x\"); throw new Error(\"boom"` {
		t.Fatalf("jsString() = %q", got)
	}
}

func TestDecodeObserveOptions(t *testing.T) {
	t.Parallel()

	got, err := decodeObserveOptions(json.RawMessage(
		`{"eventsAfter":"9","eventTypes":["pointer.select"],"eventLimit":25}`,
	))
	if err != nil {
		t.Fatalf("decodeObserveOptions() error = %v", err)
	}
	if got.EventsAfter != "9" ||
		len(got.EventTypes) != 1 ||
		got.EventLimit != 25 {
		t.Fatalf("decodeObserveOptions() = %#v", got)
	}
	for _, raw := range []string{
		`{"eventLimit":1001}`,
		`{"unknown":true}`,
		`{} {}`,
	} {
		if _, err := decodeObserveOptions(json.RawMessage(raw)); err == nil {
			t.Errorf("decodeObserveOptions(%s) succeeded, want error", raw)
		}
	}
}
