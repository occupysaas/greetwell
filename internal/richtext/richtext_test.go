package richtext

import (
	"regexp"
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	t.Parallel()
	for source, want := range map[string]string{
		"":                      "",
		" \n ":                  "",
		"<p> </p><div></div>":   "",
		"Thanks again :)":       "<p>Thanks again :)</p>",
		"a < b & c\nd\n\n\n\ne": "<p>a &lt; b &amp; c<br>d</p><p>e</p>",
		"&lt;b&gt;":             "<p>&lt;b&gt;</p>",
		"Hi <b>Rosa</b>":        "<p>Hi <b>Rosa</b></p>",
		"<html> <body>  <h2>A List</h2>  <ul>   <li>Coffee</li>   <li>Tea</li> </ul> </body> </html>": "<h2>A List</h2><ul><li>Coffee</li><li>Tea</li></ul>",
		"<div>One</div><div>Two<br>3</div>":                                               "<p>One</p><p>Two<br>3</p>",
		"<div>x<div>y</div>z</div>":                                                       "<p>x</p><p>y</p><p>z</p>",
		`<strong class=x style="position:fixed">a</strong>`:                               "<p><b>a</b></p>",
		`<a href="https://a.example/?x=1&y=2" onclick=x>go</a>`:                           `<p><a href="https://a.example/?x=1&amp;y=2">go</a></p>`,
		`<a href="mailto:a@example.com">a</a>`:                                            `<p><a href="mailto:a@example.com">a</a></p>`,
		`<a href="/admin">a</a> <a href="//x.example">b</a>`:                              "<p>a b</p>",
		`<img src="https://a.example/p.gif">`:                                             `<p><a href="https://a.example/p.gif">https://a.example/p.gif</a></p>`,
		`<a href="https://a.example/"><img src="https://b.example/p.gif" alt="logo"></a>`: `<p><a href="https://a.example/">logo</a></p>`,
		"<table><tr><td>a</td><td>b</td></tr><tr><td>c</td></tr></table>":                 "<p>a b</p><p>c</p>",
		"<pre>\n\n a\n  b</pre>":                                                          "<pre>\n\n a\n  b</pre>",
		"<ul>x<li><p>a</p>b</li></ul>":                                                    "<ul><li>x</li><li><p>a</p>b</li></ul>",
		"<b>x<b>y</b></b>":                                                                "<p><b>xy</b></p>",
		"<b><p>x</p></b>":                                                                 "<p>x</p>",
		"<h5>x</h5><blockquote>y</blockquote><hr>":                                        "<h3>x</h3><blockquote><p>y</p></blockquote><hr>",
		strings.Repeat("<b><i>", 5000):                                                    FromText(strings.Repeat("<b><i>", 5000)),
	} {
		if got := Clean(source); got != want {
			t.Errorf("Clean(%.200q)\n got %.300q\nwant %.300q", source, got, want)
		}
	}
}

// allowed is everything that may be in an answer.
var allowed = regexp.MustCompile(`^(?:[^<>]|</?(?:p|b|i|u|s|code|pre|blockquote|ul|ol|li|h1|h2|h3)>|<br>|<hr>|<a href="(?:https?://|mailto:|tel:)[^"<>]*">|</a>)*$`)

var attacks = []string{
	`<script>alert(1)</script>`, `<img src=x onerror=alert(1)>`, `<svg onload=alert(1)>`, `<svg><style><img src=x onerror=alert(1)></style></svg>`,
	`<a href="javascript:alert(1)">x</a>`, `<a href=" java&#10;script:alert(1)">x</a>`, `<a href="JaVaScRiPt:alert(1)">x</a>`, `<a href="data:text/html,<script>alert(1)</script>">x</a>`,
	`<a href='https://a.example/"onmouseover="alert(1)'>x</a>`, `<a href="https://a.example/" "><script>x</a>`, `<iframe src="https://a.example"></iframe>`,
	`<math><mtext><table><mglyph><style><!--</style><img title="--&gt;&lt;img src=1 onerror=alert(1)&gt;">`,
	`<noscript><p title="</noscript><img src=x onerror=alert(1)>">`, `<form><math><mtext></form><form><mglyph><style></math><img src onerror=alert(1)>`,
	`<!--><img src=x onerror=alert(1)>-->`, `<![CDATA[<img src=x onerror=alert(1)>]]>`, `<textarea><img src=x onerror=alert(1)></textarea>`,
	`<p>&lt;script&gt;alert(1)&lt;/script&gt;</p>`, `<style>@import "https://a.example"</style>`, `<base href="https://a.example">`, `<meta http-equiv=refresh content="0;url=https://a.example">`,
	`<input autofocus onfocus=alert(1)>`, `<b <script>alert(1)</script>`, `<<script>alert(1)//<</script>`, "<p>\x00<scr\x00ipt>x", `<table><a href="https://a.example"><table><a href="https://b.example">x`,
	`<pre><img src=x onerror=alert(1)>&lt;img src=x&gt;</pre>`, `<select><style></select><img src=x onerror=alert(1)></style>`, `<ul><b><li>a<ul>b</ul><p>c</b>d</ul>e`,
}

func check(t *testing.T, source string) {
	t.Helper()
	clean := Clean(source)
	if !allowed.MatchString(clean) {
		t.Errorf("Clean(%q) lets through %q", source, clean)
	}
	if again := Clean(clean); again != clean {
		t.Errorf("Clean(%q) isn't stable:\n%q\n%q", source, clean, again)
	}
	Text(clean)
}

func TestAttacks(t *testing.T) {
	t.Parallel()
	for _, source := range attacks {
		check(t, source)
	}
}

func FuzzClean(f *testing.F) {
	for _, source := range attacks {
		f.Add(source)
	}
	f.Fuzz(check)
}

func TestText(t *testing.T) {
	t.Parallel()
	clean := Clean(`<h1>Hi</h1><p>a &lt; b<br>c</p><ul><li>One</li><li>Two</li></ul><a href="https://a.example/">here</a> <a href="mailto:a@example.com">a@example.com</a>`)
	want := "Hi\n\na < b\nc\n\n- One\n- Two\n\nhere (https://a.example/) a@example.com"
	if got := Text(clean); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
