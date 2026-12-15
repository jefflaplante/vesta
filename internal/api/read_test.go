package api

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseLayoutShapes(t *testing.T) {
	want := [][]int{{8, 9, 0}, {0, 0, 63}}
	for name, body := range map[string]string{
		"bare rows":              `[[8,9,0],[0,0,63]]`,
		"under message":          `{"message":[[8,9,0],[0,0,63]]}`,
		"message as a string":    `{"message":"[[8,9,0],[0,0,63]]"}`,
		"under layout":           `{"layout":[[8,9,0],[0,0,63]]}`,
		"cloud":                  `{"currentMessage":{"layout":[[8,9,0],[0,0,63]]}}`,
		"cloud, layout a string": `{"currentMessage":{"id":"x","layout":"[[8,9,0],[0,0,63]]"}}`,
		"with space around":      "\n {\"message\": [[8,9,0],[0,0,63]]}\n",
	} {
		got, err := parseLayout([]byte(body))
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}

// An answer of a shape nobody has seen says which keys it had, and never
// what was in them.
func TestParseLayoutUnknownShapeNamesItsKeys(t *testing.T) {
	_, err := parseLayout([]byte(`{"zeta":"secret-value","alpha":{"rows":[[1]]}}`))
	if err == nil || !strings.Contains(err.Error(), "[alpha zeta]") || strings.Contains(err.Error(), "secret-value") {
		t.Errorf("error: %v", err)
	}
	for _, body := range []string{``, `42`, `{"message":"not rows"}`} {
		if _, err := parseLayout([]byte(body)); err == nil {
			t.Errorf("%q parsed", body)
		}
	}
}
