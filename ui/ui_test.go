package ui

import (
	"bytes"
	"testing"
)

// Servers that host the page fill these places: they are part of what the page gives them.
func TestThePlacesAServerFills(t *testing.T) {
	for _, place := range []string{`<script type="application/json" id="boot">null</script>`, `<script type="application/json" id="host-data">null</script>`, "<style>", "</style>"} {
		if n := bytes.Count(HTML, []byte(place)); n != 1 {
			t.Errorf("%s is in the page %d times", place, n)
		}
	}
}
