package markdown

import (
	"strings"
	"testing"
)

// A formula written inside an attribute value (link title, image alt, raw HTML
// attribute) must stay plain text there: math markup would close the attribute
// early and drop whatever the sanitizer added after it.
func TestMathInsideAttributesStaysText(t *testing.T) {
	r := New()
	for name, body := range map[string]string{
		"link title": `[l](https://e.com/ "t $y$ z")`,
		"image alt":  `![a $y$ b](https://e.com/i.png)`,
		"raw html":   `<a title="t $y$ z" href="https://e.com/">l</a>`,
	} {
		got := r.Render(body)
		if strings.Contains(got, mathNonce) {
			t.Errorf("%s: token left in output: %s", name, got)
		}
		if strings.Contains(got, `="t <span`) || strings.Contains(got, `="a <span`) {
			t.Errorf("%s: math markup inside an attribute: %s", name, got)
		}
		if strings.Contains(got, "<a ") && !strings.Contains(got, `rel="nofollow`) {
			t.Errorf("%s: link lost rel=nofollow: %s", name, got)
		}
		if !strings.Contains(got, "$y$") {
			t.Errorf("%s: formula text lost: %s", name, got)
		}
	}
	// Math in text still becomes an element.
	if got := r.Render("so $y$ here"); !strings.Contains(got, `<span class="math-inline" data-tex="y">$y$</span>`) {
		t.Errorf("text math: %s", got)
	}
}
