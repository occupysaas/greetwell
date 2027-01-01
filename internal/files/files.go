// Package files checks files that people send, and fetches pictures from the web.
package files

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // for their sizes
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
)

const (
	// Most is how many files a message can have.
	Most = 10
	// Largest is the size of one, and LargestTogether of all in a message.
	Largest         = 10 << 20
	LargestTogether = 25 << 20
)

// File is one that was checked.
type File struct {
	Name, Type    string
	Width, Height *int
	Data          []byte
}

// pictures are what a browser may show. SVG isn't one, because it can have scripts.
var pictures = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

// Picture says whether a browser may show this type rather than download it.
func Picture(contentType string) bool { return slices.Contains(pictures, contentType) }

// Program checks visitor uploads only. Teammates and email can still send programs.
func Program(name string, data []byte) bool {
	switch strings.ToLower(path.Ext(strings.TrimRight(cleanName(name), ". "))) {
	case ".exe", ".com", ".scr", ".pif", ".msi", ".msp", ".bat", ".cmd", ".ps1",
		".vbs", ".vbe", ".js", ".jse", ".wsf", ".wsh", ".hta", ".lnk", ".cpl",
		".reg", ".jar", ".app", ".dmg", ".pkg", ".deb", ".rpm", ".apk", ".sh":
		return true
	}
	if len(data) >= 4 {
		switch binary.BigEndian.Uint32(data) {
		case 0x7f454c46, 0xfeedface, 0xfeedfacf, 0xcefaedfe, 0xcffaedfe, 0xcafebabe:
			return true
		}
	}
	// Ordinary text can start with MZ. Check where the DOS header points.
	if len(data) >= 64 && string(data[:2]) == "MZ" {
		offset := int64(binary.LittleEndian.Uint32(data[60:]))
		if offset+2 <= int64(len(data)) {
			switch string(data[offset : offset+2]) {
			case "PE", "NE", "LE", "LX":
				return true
			}
		}
	}
	return bytes.HasPrefix(data, []byte("#!"))
}

// New checks a file. claimed is the type that its sender says it has.
func New(name, claimed string, data []byte) (File, error) {
	if len(data) == 0 {
		return File{}, errors.New("A file is empty.")
	}
	if len(data) > Largest {
		return File{}, fmt.Errorf("A file can have at most %d MB.", Largest>>20)
	}
	f := File{Name: cleanName(name), Data: data}
	// What it is counts, not what someone says.
	if f.Type = http.DetectContentType(data); Picture(f.Type) {
		if c, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
			f.Width, f.Height = &c.Width, &c.Height
		}
		return f, nil
	}
	f.Type = "application/octet-stream"
	if kind, _, err := mime.ParseMediaType(claimed); err == nil && len(kind) <= 100 && !strings.HasPrefix(kind, "image/") {
		f.Type = kind
	}
	return f, nil
}

func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		// Such as the one that writes a name backwards, to hide an .exe.
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, strings.ReplaceAll(name, `\`, "/"))
	name = strings.TrimSpace(path.Base(name))
	if letters := []rune(name); len(letters) > 200 {
		name = string(letters[len(letters)-200:])
	}
	if name == "" || name == "." || name == "/" || name == ".." {
		return "file"
	}
	return name
}

// Fetcher gets pictures from addresses that someone sent. It never goes to an address of
// a private network, so that nobody can look around there through this server.
type Fetcher struct{ client *http.Client }

// NewFetcher returns a Fetcher. allowed says which addresses it may go to: it is Public,
// except in tests.
func NewFetcher(allowed func(netip.AddrPort) bool) *Fetcher {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		// After the name was looked up, so that no answer can change any more.
		to, err := netip.ParseAddrPort(address)
		if err != nil || !allowed(to) {
			return errors.New("not a public address")
		}
		return nil
	}}
	return &Fetcher{&http.Client{
		Timeout: 15 * time.Second,
		// No proxy: it would do the looking up.
		Transport: &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second, DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) > 3 {
				return errors.New("too many redirects")
			}
			return webAddress(r.URL)
		},
	}}
}

func webAddress(u *url.URL) error {
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return errors.New("not a web address")
	}
	return nil
}

// reserved are networks that aren't the public internet, besides those that netip knows.
var reserved = func() []netip.Prefix {
	var all []netip.Prefix
	for _, text := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		// These can lead to an IPv4 address.
		"::/96", "64:ff9b::/96", "64:ff9b:1::/48", "2002::/16", "2001::/23", "2001:db8::/32", "100::/64", "fec0::/10"} {
		all = append(all, netip.MustParsePrefix(text))
	}
	return all
}()

// Public says whether an address is a web server on the public internet.
func Public(to netip.AddrPort) bool {
	ip := to.Addr().Unmap().WithZone("")
	if to.Port() != 80 && to.Port() != 443 {
		return false
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	return !slices.ContainsFunc(reserved, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// Pictures fetches all of them at the same time, or returns an error for the sender.
func (f *Fetcher) Pictures(ctx context.Context, addresses []string) ([]File, error) {
	found, problems := make([]File, len(addresses)), make([]error, len(addresses))
	var wait sync.WaitGroup
	for i, address := range addresses {
		wait.Go(func() { found[i], problems[i] = f.picture(ctx, address) })
	}
	wait.Wait()
	for _, err := range problems {
		if err != nil {
			return nil, err
		}
	}
	return found, nil
}

func (f *Fetcher) picture(ctx context.Context, address string) (File, error) {
	// One text for all reasons: it must not tell what is in the network of the server.
	failed := errors.New("There is no picture at one of these addresses, or it can't be reached.")
	u, err := url.Parse(address)
	if err != nil || webAddress(u) != nil {
		return File{}, failed
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return File{}, failed
	}
	req.Header.Set("Accept", strings.Join(pictures, ", "))
	req.Header.Set("User-Agent", "Greetwell")
	res, err := f.client.Do(req)
	if err != nil {
		return File{}, failed
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return File{}, failed
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, Largest+1))
	if err != nil {
		return File{}, failed
	}
	file, err := New(u.Path, "", data)
	if err != nil {
		return File{}, err
	}
	if !Picture(file.Type) {
		return File{}, failed
	}
	return file, nil
}
