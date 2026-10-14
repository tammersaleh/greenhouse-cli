package api

import (
	"bytes"

	"golang.org/x/net/html"
)

// parseCSRFToken reads the content of <meta name="csrf-token"> from a Rails
// page. The tokenizer decodes attribute entities once. An absent or empty
// token is not ok.
func parseCSRFToken(page []byte) (string, bool) {
	z := html.NewTokenizer(bytes.NewReader(page))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return "", false
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			if string(name) != "meta" || !hasAttr {
				continue
			}
			var isToken bool
			var content string
			for {
				k, v, more := z.TagAttr()
				switch string(k) {
				case "name":
					isToken = string(v) == "csrf-token"
				case "content":
					content = string(v)
				}
				if !more {
					break
				}
			}
			if isToken {
				return content, content != ""
			}
		}
	}
}
