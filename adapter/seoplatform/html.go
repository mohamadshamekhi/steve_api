package seoplatform

import (
	"net/url"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// draftTags is everything the platform may put in a draft; other markup is dropped and its text kept.
var draftTags = map[string]bool{"h2": true, "h3": true, "p": true, "ul": true, "ol": true, "li": true, "strong": true, "a": true}

// dropWithText are elements whose content is not text for a reader.
var dropWithText = map[string]bool{"script": true, "style": true, "iframe": true, "noscript": true, "template": true, "textarea": true, "title": true, "svg": true, "math": true, "object": true}

// sanitizeDraft rebuilds a draft's HTML from the allowed tags only. The sole attribute kept is a link's href.
func sanitizeDraft(s string) string {
	var b strings.Builder
	z := html.NewTokenizer(strings.NewReader(s))
	skip, depth := "", 0
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return strings.TrimSpace(b.String())
		}
		t := z.Token()
		if skip != "" {
			if t.Data == skip && tt == html.StartTagToken {
				depth++
			}
			if t.Data == skip && tt == html.EndTagToken {
				if depth--; depth == 0 {
					skip = ""
				}
			}
			continue
		}
		switch tt {
		case html.TextToken:
			b.WriteString(html.EscapeString(t.Data))
		case html.StartTagToken:
			if dropWithText[t.Data] {
				skip, depth = t.Data, 1
				continue
			}
			if !draftTags[t.Data] {
				continue
			}
			b.WriteString("<" + t.Data)
			if t.Data == "a" {
				for _, a := range t.Attr {
					if a.Key == "href" && safeURL(a.Val) {
						b.WriteString(` href="` + html.EscapeString(strings.TrimSpace(a.Val)) + `"`)
						break
					}
				}
			}
			b.WriteString(">")
		case html.EndTagToken:
			if draftTags[t.Data] {
				b.WriteString("</" + t.Data + ">")
			}
		}
	}
}

// scheme is a URL's scheme the way a browser sees it: control characters and spaces in it are ignored.
func scheme(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	i := strings.IndexAny(s, ":/?#")
	if i < 0 || s[i] != ':' {
		return ""
	}
	return strings.ToLower(s[:i])
}

func safeURL(s string) bool {
	if _, err := url.Parse(strings.TrimSpace(s)); err != nil {
		return false
	}
	switch scheme(s) {
	case "", "http", "https":
		return true
	}
	return false
}

// passive are the elements that only show text, tables and pictures.
var passive = map[string]bool{
	"a": true, "abbr": true, "article": true, "aside": true, "b": true, "blockquote": true, "br": true, "caption": true,
	"cite": true, "code": true, "col": true, "colgroup": true, "dd": true, "del": true, "details": true, "div": true,
	"dl": true, "dt": true, "em": true, "figcaption": true, "figure": true, "h1": true, "h2": true, "h3": true, "h4": true,
	"h5": true, "h6": true, "hr": true, "i": true, "img": true, "ins": true, "kbd": true, "li": true, "mark": true,
	"ol": true, "p": true, "picture": true, "pre": true, "q": true, "s": true, "section": true, "small": true,
	"source": true, "span": true, "strong": true, "sub": true, "summary": true, "sup": true, "table": true, "tbody": true,
	"td": true, "tfoot": true, "th": true, "thead": true, "time": true, "tr": true, "u": true, "ul": true, "wbr": true,
}

// activeParts lists what in a body could run code or load another page: every element that is not passive (with its
// attributes and, for scripts and styles, its content), event handlers, and links with an unusual scheme.
func activeParts(s string) []string {
	var out []string
	z := html.NewTokenizer(strings.NewReader(s))
	raw := false
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			sort.Strings(out)
			return out
		}
		t := z.Token()
		switch tt {
		case html.TextToken:
			if raw {
				out = append(out, "text "+t.Data)
			}
		case html.EndTagToken:
			raw = false
		case html.StartTagToken, html.SelfClosingTagToken:
			raw = t.Data == "script" || t.Data == "style"
			if !passive[t.Data] {
				out = append(out, t.String())
				continue
			}
			for _, a := range t.Attr {
				k := strings.ToLower(a.Key)
				switch {
				case strings.HasPrefix(k, "on"), k == "srcdoc":
					out = append(out, t.Data+" "+k+"="+a.Val)
				case k == "href", k == "src", k == "xlink:href":
					sc := scheme(a.Val)
					ok := sc == "" || sc == "http" || sc == "https" || (k == "href" && (sc == "tel" || sc == "mailto")) ||
						(t.Data == "img" && sc == "data")
					if !ok {
						out = append(out, t.Data+" "+k+"="+a.Val)
					}
				}
			}
		}
	}
}

// addsActive reports whether after holds an active part that before does not. An editor may have put an embed or an
// HTML block in a body, and that must survive an approved change; the platform may never bring in a new one.
func addsActive(before, after string) bool {
	have := map[string]int{}
	for _, p := range activeParts(before) {
		have[p]++
	}
	for _, p := range activeParts(after) {
		if have[p]--; have[p] < 0 {
			return true
		}
	}
	return false
}
