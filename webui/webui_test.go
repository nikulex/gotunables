package webui

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"testing"
)

func TestThePageIsThatOfARelease(t *testing.T) {
	if got := fmt.Sprintf("%x", sha256.Sum256(HTML)); got != sum {
		t.Error("index.html is not what was fetched: do not edit it here, see README.md")
	}
	if Version == "local" {
		t.Error("the page is a local file: fetch a tag of tuneboard before releasing, see README.md")
	}
}

// Servers that host the page fill these places: they are part of what the page gives them.
func TestThePlacesAServerFills(t *testing.T) {
	for _, place := range []string{`<title>tunables</title>`, `<span class="bar-title" id="name">tunables</span>`, `<h1 class="hero-title" id="heroName">tunables</h1>`, `<p class="hero-desc" id="desc"></p>`, `<script type="application/json" id="boot">null</script>`, `<script type="application/json" id="host-data">null</script>`, "<style>", "</style>"} {
		if n := bytes.Count(HTML, []byte(place)); n != 1 {
			t.Errorf("%s is in the page %d times", place, n)
		}
	}
}
