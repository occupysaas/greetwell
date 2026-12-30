// Package richtext turns HTML from anywhere into a small, safe part of it.
//
// The HTML is parsed as a browser would, and written again from nothing with the few
// tags that messages need. Nothing is copied over unless it is on a list here.
package richtext

import (
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// inlines are the tags inside a line, and what they become.
var inlines = map[atom.Atom]string{
	atom.B: "b", atom.Strong: "b", atom.I: "i", atom.Em: "i", atom.U: "u", atom.S: "s", atom.Strike: "s", atom.Del: "s", atom.Code: "code",
}

// blocks stand on their own. Those with a name are kept, the others only separate.
var blocks = map[atom.Atom]string{
	atom.P: "p", atom.H1: "h1", atom.H2: "h2", atom.H3: "h3", atom.H4: "h3", atom.H5: "h3", atom.H6: "h3",
	atom.Ul: "ul", atom.Ol: "ol", atom.Blockquote: "blockquote", atom.Pre: "pre", atom.Hr: "hr",
	atom.Li: "", atom.Div: "", atom.Section: "", atom.Article: "", atom.Header: "", atom.Footer: "", atom.Main: "", atom.Aside: "", atom.Nav: "",
	atom.Figure: "", atom.Figcaption: "", atom.Address: "", atom.Dl: "", atom.Dt: "", atom.Dd: "", atom.Center: "", atom.Form: "", atom.Fieldset: "",
	atom.Table: "", atom.Caption: "", atom.Thead: "", atom.Tbody: "", atom.Tfoot: "", atom.Tr: "",
}

// hidden have no text for a reader.
var hidden = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Template: true, atom.Iframe: true, atom.Object: true, atom.Embed: true, atom.Noscript: true, atom.Noembed: true,
	atom.Noframes: true, atom.Title: true, atom.Head: true, atom.Select: true, atom.Textarea: true, atom.Audio: true, atom.Video: true, atom.Canvas: true, atom.Svg: true, atom.Math: true,
}

var body = &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}

// Clean returns source with only safe tags, or empty text if there is nothing to read.
// Text without tags keeps its lines.
func Clean(source string) string {
	// Neither can be stored.
	source = strings.ReplaceAll(strings.ToValidUTF8(source, "\uFFFD"), "\x00", "")
	if !hasTags(source) {
		return FromText(html.UnescapeString(source))
	}
	nodes, err := html.ParseFragment(strings.NewReader(source), body)
	if err != nil {
		// Such as thousands of tags inside each other.
		return FromText(source)
	}
	w := &writer{open: map[string]bool{}}
	w.flow(nodes, true)
	return w.out.String()
}

func hasTags(source string) bool {
	for tokens := html.NewTokenizer(strings.NewReader(source)); ; {
		switch tokens.Next() {
		case html.ErrorToken:
			return false
		case html.TextToken:
		default:
			return true
		}
	}
}

var manyLines = regexp.MustCompile(`\n{3,}`)

func tidy(text string) string {
	return strings.TrimSpace(manyLines.ReplaceAllString(text, "\n\n"))
}

var (
	wide   = regexp.MustCompile("[ \t\f]+")
	around = regexp.MustCompile(" ?\n ?")
)

// FromText writes plain text as paragraphs.
func FromText(text string) string {
	// A browser shows several spaces as one.
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	text = tidy(around.ReplaceAllString(wide.ReplaceAllString(text, " "), "\n"))
	if text == "" {
		return ""
	}
	var out strings.Builder
	for paragraph := range strings.SplitSeq(text, "\n\n") {
		out.WriteString("<p>" + strings.ReplaceAll(html.EscapeString(paragraph), "\n", "<br>") + "</p>")
	}
	return out.String()
}

type writer struct {
	out strings.Builder
	// open are the inline tags around this place. None is ever inside itself.
	open map[string]bool
}

// flow writes blocks and text beside each other. With wrap, text becomes a paragraph.
func (w *writer) flow(nodes []*html.Node, wrap bool) {
	var line strings.Builder
	flush := func() {
		text := oneLine(line.String())
		line.Reset()
		if text == "" {
			return
		}
		if wrap {
			text = "<p>" + text + "</p>"
		}
		w.out.WriteString(text)
	}
	for _, n := range nodes {
		if n.Type != html.ElementNode || !hasBlock(n) {
			line.WriteString(w.inline(n))
			continue
		}
		flush()
		w.block(n)
	}
	flush()
}

// oneLine removes spaces that come together where a tag was left out. Addresses have none.
func oneLine(line string) string { return strings.Trim(wide.ReplaceAllString(line, " "), " ") }

func (w *writer) block(n *html.Node) {
	if hidden[n.DataAtom] {
		return
	}
	name := blocks[n.DataAtom]
	switch name {
	case "hr":
		w.out.WriteString("<hr>")
	case "pre":
		if text := textOf(n); strings.TrimSpace(text) != "" {
			if strings.HasPrefix(text, "\n") {
				text = "\n" + text // a browser leaves out the first one
			}
			w.out.WriteString("<pre>" + html.EscapeString(text) + "</pre>")
		}
	case "ul", "ol":
		inner := w.inside(func() {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				children := []*html.Node{c}
				if c.DataAtom == atom.Li {
					children = childrenOf(c)
				}
				if item := w.inside(func() { w.flow(children, false) }); item != "" {
					w.out.WriteString("<li>" + item + "</li>")
				}
			}
		})
		w.wrap(name, inner)
	case "blockquote":
		w.wrap(name, w.inside(func() { w.flow(childrenOf(n), true) }))
	default:
		children := childrenOf(n)
		for _, c := range children {
			if hasBlock(c) {
				w.flow(children, true)
				return
			}
		}
		if name == "" {
			name = "p"
		}
		var line strings.Builder
		for _, c := range children {
			line.WriteString(w.inline(c))
		}
		w.wrap(name, oneLine(line.String()))
	}
}

// inside returns what do writes.
func (w *writer) inside(do func()) string {
	before := w.out
	w.out = strings.Builder{}
	do()
	inner := w.out.String()
	w.out = before
	return inner
}

func (w *writer) wrap(name, inner string) {
	if inner != "" {
		w.out.WriteString("<" + name + ">" + inner + "</" + name + ">")
	}
}

// inline returns n as a part of a line.
func (w *writer) inline(n *html.Node) string {
	if n.Type == html.TextNode {
		return html.EscapeString(spaces.ReplaceAllString(n.Data, " "))
	}
	if n.Type != html.ElementNode || hidden[n.DataAtom] {
		return ""
	}
	switch n.DataAtom {
	case atom.Br:
		return "<br>"
	case atom.Img:
		// Loading it would tell its sender who reads. So it is a link.
		text := spaces.ReplaceAllString(strings.TrimSpace(attribute(n, "alt")), " ")
		address := Link(attribute(n, "src"))
		if address == "" || w.open["a"] || !strings.HasPrefix(address, "http") {
			return html.EscapeString(text)
		}
		if text == "" {
			text = address
		}
		return `<a href="` + html.EscapeString(address) + `">` + html.EscapeString(text) + "</a>"
	}
	name, start := inlines[n.DataAtom], ""
	if name != "" {
		start = "<" + name + ">"
	}
	if n.DataAtom == atom.A {
		if address := Link(attribute(n, "href")); address != "" {
			name, start = "a", `<a href="`+html.EscapeString(address)+`">`
		}
	}
	if w.open[name] {
		name, start = "", ""
	}
	if name != "" {
		w.open[name] = true
		defer delete(w.open, name)
	}
	var inner strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		inner.WriteString(w.inline(c))
	}
	if n.DataAtom == atom.Td || n.DataAtom == atom.Th {
		return inner.String() + " "
	}
	if name == "" || inner.Len() == 0 {
		return inner.String()
	}
	return start + inner.String() + "</" + name + ">"
}

// spaces are what a browser shows as one space.
var spaces = regexp.MustCompile("[ \t\n\r\f]+")

// Link returns an address that is safe to click, or empty text.
func Link(address string) string {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil {
		return ""
	}
	switch u.Scheme { // in lower case
	case "http", "https":
		if u.Host == "" {
			return ""
		}
	case "mailto", "tel":
		if u.Opaque == "" {
			return ""
		}
	default:
		return ""
	}
	return u.String()
}

func hasBlock(n *html.Node) bool {
	if n.Type != html.ElementNode || hidden[n.DataAtom] {
		return false
	}
	if _, ok := blocks[n.DataAtom]; ok {
		return true
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if hasBlock(c) {
			return true
		}
	}
	return false
}

func childrenOf(n *html.Node) []*html.Node {
	var all []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		all = append(all, c)
	}
	return all
}

func attribute(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == name {
			return a.Val
		}
	}
	return ""
}

func textOf(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	if hidden[n.DataAtom] {
		return ""
	}
	if n.DataAtom == atom.Br {
		return "\n"
	}
	var out strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out.WriteString(textOf(c))
	}
	return out.String()
}

// Text returns what Clean wrote as plain text.
func Text(clean string) string {
	nodes, err := html.ParseFragment(strings.NewReader(clean), body)
	if err != nil {
		return ""
	}
	var out strings.Builder
	var write func(n *html.Node)
	write = func(n *html.Node) {
		if n.Type == html.TextNode {
			out.WriteString(n.Data)
			return
		}
		switch n.DataAtom {
		case atom.Br:
			out.WriteString("\n")
			return
		case atom.Li:
			out.WriteString("\n- ")
		}
		start := out.Len()
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			write(c)
		}
		switch n.DataAtom {
		case atom.A:
			address := attribute(n, "href")
			if shown := out.String()[start:]; shown != address && "mailto:"+shown != address && "tel:"+shown != address {
				out.WriteString(" (" + address + ")")
			}
		case atom.P, atom.H1, atom.H2, atom.H3, atom.Pre, atom.Blockquote, atom.Ul, atom.Ol, atom.Hr:
			out.WriteString("\n\n")
		}
	}
	for _, n := range nodes {
		write(n)
	}
	return tidy(out.String())
}
