package files

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func picture(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestNew(t *testing.T) {
	t.Parallel()
	f, err := New(`C:\photos\a.png`, "text/html", picture(t))
	if err != nil || f.Name != "a.png" || f.Type != "image/png" || *f.Width != 3 || *f.Height != 2 {
		t.Errorf("got %+v %v", f, err)
	}
	for _, c := range []struct{ name, claimed, data, wantName, wantType string }{
		{"a.svg", "image/svg+xml", "<svg onload=alert(1)>", "a.svg", "application/octet-stream"},
		{"a.png", "image/png", "<script>alert(1)</script>", "a.png", "application/octet-stream"},
		{"../../etc/passwd", "text/plain; charset=utf-8", "x", "passwd", "text/plain"},
		{"exe.\u202egnp", "nonsense//", "x", "exe.gnp", "application/octet-stream"},
		{"\r\n", "", "x", "file", "application/octet-stream"},
		{strings.Repeat("é", 300) + ".txt", "text/plain", "x", strings.Repeat("é", 196) + ".txt", "text/plain"},
	} {
		f, err := New(c.name, c.claimed, []byte(c.data))
		if err != nil || f.Name != c.wantName || f.Type != c.wantType {
			t.Errorf("New(%q, %q) = %q %q %v", c.name, c.claimed, f.Name, f.Type, err)
		}
	}
	if _, err := New("a", "", nil); err == nil {
		t.Error("took an empty file")
	}
	if _, err := New("a", "", make([]byte, Largest+1)); err == nil {
		t.Error("took a file that is too large")
	}
}

func TestPublic(t *testing.T) {
	t.Parallel()
	for address, want := range map[string]bool{
		"93.184.215.14:443": true, "93.184.215.14:80": true, "[2606:4700::1]:443": true,
		"93.184.215.14:22": false, "127.0.0.1:80": false, "10.0.0.1:80": false, "172.17.0.1:80": false, "192.168.1.1:80": false, "169.254.169.254:80": false,
		"100.64.0.1:80": false, "0.0.0.0:80": false, "224.0.0.1:80": false, "255.255.255.255:80": false, "198.18.0.1:80": false,
		"[::1]:80": false, "[::]:80": false, "[::ffff:127.0.0.1]:80": false, "[::ffff:10.0.0.1]:443": false, "[::127.0.0.1]:80": false, "[fd00::1]:80": false, "[fe80::1%eth0]:80": false,
		"[64:ff9b::a00:1]:80": false, "[2002:a00:1::]:80": false, "[ff02::1]:80": false,
	} {
		if got := Public(netip.MustParseAddrPort(address)); got != want {
			t.Errorf("Public(%s) = %v", address, got)
		}
	}
}

func TestPictures(t *testing.T) {
	t.Parallel()
	private := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("went to a private address") }))
	defer private.Close()
	data := picture(t)
	var site *httptest.Server
	site = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a.png":
			_, _ = w.Write(data)
		case "/once":
			http.Redirect(w, r, "/a.png", http.StatusFound)
		case "/around":
			http.Redirect(w, r, "/around", http.StatusFound)
		case "/private":
			http.Redirect(w, r, private.URL, http.StatusFound)
		case "/file":
			http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
		case "/page":
			_, _ = w.Write([]byte("<html>"))
		case "/endless":
			for block := make([]byte, 1<<20); ; {
				if _, err := w.Write(block); err != nil {
					return
				}
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer site.Close()
	// Only the first server counts as public here.
	public := netip.MustParseAddrPort(strings.TrimPrefix(site.URL, "http://"))
	f := NewFetcher(func(to netip.AddrPort) bool { return to == public })
	found, err := f.Pictures(t.Context(), []string{site.URL + "/a.png", site.URL + "/once"})
	if err != nil || len(found) != 2 || found[0].Name != "a.png" || !bytes.Equal(found[1].Data, data) {
		t.Errorf("got %v %v", found, err)
	}
	for _, address := range []string{site.URL + "/around", site.URL + "/private", site.URL + "/file", site.URL + "/page", site.URL + "/endless", site.URL + "/none", private.URL, "file:///etc/passwd", "gopher://a.example", "", "http://user:pw@a.example/"} {
		if _, err := f.Pictures(t.Context(), []string{site.URL + "/a.png", address}); err == nil {
			t.Errorf("took %q", address)
		}
	}
	if _, err := NewFetcher(Public).Pictures(t.Context(), []string{site.URL + "/a.png"}); err == nil {
		t.Error("went to this computer")
	}
}

func TestProgram(t *testing.T) {
	t.Parallel()
	for _, ext := range strings.Fields("exe com scr pif msi msp bat cmd ps1 vbs vbe js jse wsf wsh hta lnk cpl reg jar app dmg pkg deb rpm apk sh") {
		if !Program("a."+ext, nil) {
			t.Errorf("accepted .%s", ext)
		}
	}
	header := "MZ" + strings.Repeat("\x00", 58) + "@\x00\x00\x00"
	for _, c := range []struct {
		name, data string
		want       bool
	}{
		{"Invoice.PDF.EXE", "", true}, {"a.exe.", "", true}, {"a.exe ", "", true},
		{"a.e\u202exe", "", true},
		{"report.pdf", header + "PE\x00\x00", true}, {"report.pdf", header + "NE", true},
		{"report.pdf", header + "LE", true}, {"report.pdf", header + "LX", true},
		{"report.pdf", "\x7fELF", true}, {"report.pdf", "#!/bin/sh", true},
		{"report.pdf", "\xfe\xed\xfa\xce", true}, {"report.pdf", "\xce\xfa\xed\xfe", true},
		{"report.pdf", "\xfe\xed\xfa\xcf", true}, {"report.pdf", "\xcf\xfa\xed\xfe", true},
		{"report.pdf", "\xca\xfe\xba\xbe", true},
		{"a.pdf", "%PDF-1.4", false}, {"a.png", string(picture(t)), false},
		{"a.zip", "PK\x03\x04", false}, {"a.docx", "PK\x03\x04", false},
		{"", "", false}, {"a.txt", "MZ letters", false}, {"a.txt", header + "P", false},
		{"a.txt", header[:60] + "\xff\xff\xff\xff", false}, {"a.txt", header + "XX", false},
		{"notes.sh.txt", "", false}, {"exe", "", false},
	} {
		if Program(c.name, []byte(c.data)) != c.want {
			t.Errorf("Program(%q, %q) want %t", c.name, c.data, c.want)
		}
	}
}
